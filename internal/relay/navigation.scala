// Run by the Scala compiler in server.jar. Only this file depends on Gobra's JVM API.
import java.net.{InetAddress, ServerSocket}
import java.util.concurrent.CompletableFuture
import java.util.concurrent.CompletableFuture.completedFuture

import scala.collection.mutable
import scala.concurrent.Future
import scala.jdk.CollectionConverters._
import scala.jdk.FutureConverters._
import scala.util.{Failure, Success, Try, Using}

import com.github.difflib.DiffUtils
import com.github.difflib.algorithm.myers.MyersDiffWithLinearSpace
import com.github.difflib.patch.DeltaType
import org.bitbucket.inkytonik.kiama.util.{FileSource, Source}
import org.eclipse.lsp4j._
import org.eclipse.lsp4j.jsonrpc.Launcher
import org.eclipse.lsp4j.jsonrpc.services.JsonRequest
import org.eclipse.lsp4j.util.Ranges
import scalaz.Scalaz.futureInstance
import viper.gobra.Gobra
import viper.gobra.ast.frontend.{PIdnDef, PIdnNode, PIdnUse}
import viper.gobra.frontend.PackageResolver.RegularPackage
import viper.gobra.frontend.Parser
import viper.gobra.frontend.Source.{FromFileSource, TransformableSource}
import viper.gobra.frontend.info.{Info, TypeInfo}
import viper.gobra.frontend.info.base.SymbolTable.WithArguments
import viper.gobra.reporting.{NegativeVerifierResult, NoopReporter, VerifierResult}
import viper.gobraserver._

// Keep the Gobra server's port handshake and one connection per editor session.
def serve(): Unit = {
  val config = new ServerConfig(Seq("--port", "0"))
  implicit val executor: DefaultGobraServerExecutionContext =
    new DefaultGobraServerExecutionContext(Some(config.nThreads))
  val server = new NavigationServer(config)
  val launcher = new Launcher.Builder[IdeLanguageClient]()
    .setLocalService(server)
    .setRemoteInterface(classOf[IdeLanguageClient])
    .setClassLoader(classOf[IdeLanguageClient].getClassLoader)
    .setExecutorService(executor.service)

  try Using.resource(new ServerSocket(0, 1, InetAddress.getByName("127.0.0.1"))) { listener =>
    println(s"<GobraServerPort:${listener.getLocalPort}>")
    Using.resource(listener.accept()) { socket =>
      val rpc = launcher.setInput(socket.getInputStream).setOutput(socket.getOutputStream).create()
      server.connect(rpc.getRemoteProxy)
      rpc.startListening().get()
    }
  } finally executor.terminate()
}

final class NavigationServer(config: ServerConfig)(implicit executor: GobraServerExecutionContext)
    extends GobraServerService(config) {
  private val snapshots = new Snapshots

  override def initialize(params: InitializeParams): CompletableFuture[InitializeResult] =
    super.initialize(params).thenApply { result =>
      val caps = result.getCapabilities
      caps.setHoverProvider(true)
      caps.setDefinitionProvider(true)
      caps.setReferencesProvider(true)
      result
    }

  @JsonRequest("textDocument/hover")
  def hover(params: TextDocumentPositionParams): CompletableFuture[Hover] =
    completedFuture(snapshots.at(params).map { case (site, member) =>
      new Hover(new MarkupContent("plaintext", member.signature), site.getRange)
    }.orNull)

  @JsonRequest("textDocument/definition")
  def definition(params: TextDocumentPositionParams): CompletableFuture[java.util.List[Location]] =
    completedFuture(snapshots.at(params).map(_._2.definition).toList.asJava)

  @JsonRequest("textDocument/references")
  def references(params: ReferenceParams): CompletableFuture[java.util.List[Location]] = {
    val sites = snapshots.at(params).toList.flatMap { case (_, member) =>
      member.references(params.getContext.isIncludeDeclaration)
    }
    completedFuture(sites.asJava)
  }

  override def verify(input: VerifierConfig): CompletableFuture[String] = {
    val start = snapshots.invalidate(input.fileData.iterator.map(_.fileUri))
    val verification = super.verify(input)
    // A failed proof still has type information. Keep the original future so
    // LSP cancellation reaches Gobra and indexing never holds up the save queue.
    verification.asScala.flatMap(_ => analyze(input)).onComplete {
      case Success(Some(index)) => snapshots.publish(start, index)
      case Failure(err) if !verification.isCancelled =>
        System.err.println(s"Cannot index Gobra package: $err")
      case _ => ()
    }
    verification
  }

  override def didOpen(params: DidOpenTextDocumentParams): Unit = {
    super.didOpen(params)
    val doc = params.getTextDocument
    snapshots.buffer(doc.getUri, Some(doc.getText))
  }

  override def didChange(params: DidChangeTextDocumentParams): Unit = {
    snapshots.buffer(params.getTextDocument.getUri, None)
    super.didChange(params)
  }

  override def didClose(params: DidCloseTextDocumentParams): Unit = {
    snapshots.clearBuffer(params.getTextDocument.getUri)
    super.didClose(params)
  }

  override def didSave(params: DidSaveTextDocumentParams): Unit = {
    val uri = params.getTextDocument.getUri
    snapshots.invalidate(List(uri))
    snapshots.clearBuffer(uri)
    super.didSave(params)
  }

  override def didChangeWatchedFiles(params: DidChangeWatchedFilesParams): Unit = {
    snapshots.invalidate(params.getChanges.asScala.iterator.map(_.getUri))
    super.didChangeWatchedFiles(params)
  }
}

// Edits hide affected packages until save or discard. Save also invalidates
// late analysis results, including those whose imports were unknown at launch.
final class Snapshots {
  private var generations = Map.empty[String, Long]
  private var checked = List.empty[PackageIndex]
  // Keep the text supplied on open until an edit (None), save or close.
  private var buffers = Map.empty[String, Option[String]]

  def buffer(uri: String, text: Option[String]): Unit = synchronized {
    buffers += canonicalUri(uri) -> text.map(_.replace("\r\n", "\n"))
  }

  def clearBuffer(uri: String): Unit = synchronized {
    buffers -= canonicalUri(uri)
  }

  def invalidate(uris: IterableOnce[String]): Map[String, Long] = synchronized {
    val files = uris.iterator.map(canonicalUri).toSet
    checked = checked.filterNot(index => files.exists(index.sources.contains))
    files.foreach(uri => generations += uri -> (generations.getOrElse(uri, 0L) + 1))
    generations
  }

  def publish(start: Map[String, Long], index: PackageIndex): Unit = synchronized {
    if (index.sources.keysIterator.forall(uri => generations.get(uri) == start.get(uri)))
      checked = index :: checked
  }

  def at(params: TextDocumentPositionParams): Option[(Location, Callable)] = synchronized {
    val uri = canonicalUri(params.getTextDocument.getUri)
    checked.iterator.filter(_.sources.contains(uri)).filter { index =>
      index.sources.forall { case (file, source) => buffers.get(file).forall(_.contains(source)) }
    }.flatMap(_.at(uri, params.getPosition)).nextOption()
  }
}

def canonicalUri(uri: String): String =
  Try(Helper.uri2Path(uri).normalize.toUri.toASCIIString).getOrElse(uri)

// Use the server's file selection, in-file options and parser/type checker
// caches. With serverMode disabled, Helper does not need a verification backend.
def analyze(input: VerifierConfig)(implicit executor: GobraServerExecutionContext): Future[Option[PackageIndex]] = {
  val local = input.copy(gobraSettings = input.gobraSettings.copy(serverMode = false))
  Helper.getFileModeConfig(local, null, NoopReporter, stopAfterEncoding = true).config match {
    case Right(config) if config.packageInfoInputMap.size == 1 =>
      val pkg = config.packageInfoInputMap.keys.head
      val result = for {
        flags <- new Gobra().getAndMergeInFileConfig(config, pkg)
        parsed <- Parser.parse(flags, pkg)
        info <- Info.check(flags, RegularPackage(pkg.id), parsed)
          .leftMap(errors => VerifierResult.Failure(errors): NegativeVerifierResult)
      } yield packageIndex(info, parsed.values)
      result.run.map(_.toOption)
    case _ => Future.successful(None)
  }
}

final class PackageIndex(
  val sources: Map[String, String],
  sites: Map[String, Vector[(Location, Callable)]]
) {
  def at(uri: String, pos: Position): Option[(Location, Callable)] =
    sites.getOrElse(uri, Vector.empty).find { case (site, _) =>
      val range = site.getRange
      Ranges.containsPosition(range, pos) && pos != range.getEnd
    }
}

def packageIndex(info: TypeInfo, parsed: Iterable[Parser.ParseResult]): PackageIndex = {
  val positions = new SourceMap(parsed)
  val byDefinition = bindings(info, positions).groupBy(_.definition)
  val sites = byDefinition.iterator.flatMap { case (definition, group) =>
    val member = new Callable(definition, group.head.signature, group.map(_.site))
    member.references(includeDeclaration = true).map(_ -> member)
  }
  new PackageIndex(positions.sources, sites.toVector.groupBy(_._1.getUri))
}

final class Callable(val definition: Location, val signature: String, sites: Vector[Location]) {
  private val uses = sites.distinct.filterNot(_ == definition).sortBy { site =>
    val start = site.getRange.getStart
    (site.getUri, start.getLine, start.getCharacter)
  }

  def references(includeDeclaration: Boolean): Vector[Location] =
    if (includeDeclaration) definition +: uses else uses
}

final class Binding(val site: Location, val definition: Location, val signature: String)

// The owning context provides positions for imported declarations. A spelling
// or a structural AST comparison would merge distinct same-name members.
def bindings(info: TypeInfo, positions: SourceMap): Vector[Binding] = {
  val names = info.tree.nodes.collect {
    case id: PIdnUse => id
    case id: PIdnDef => id
  }
  for {
    id <- names.toVector
    symbol <- Try(info.regular(id)).toOption
    if symbol.isInstanceOf[WithArguments]
    decl <- symbol.rep.productIterator.collectFirst { case d: PIdnDef => d }
    definition <- positions.location(symbol.context.getTypeInfo, decl)
    site <- positions.location(info, id)
  } yield new Binding(site, definition, symbol.rep.formattedShort.trim)
}

final class SourceMap(parsed: Iterable[Parser.ParseResult]) {
  // The parser retains primary inputs as FileSource and imports as FromFileSource.
  private val files: Map[String, Source] = parsed.iterator.flatMap(_.toOption).flatMap(_._1).collect {
    case file: FileSource => file.name -> file
    case file: FromFileSource if !file.builtin && file.path.isAbsolute => file.name -> file
  }.toMap
  private val offsets = mutable.Map.empty[String, Map[Int, Int]]

  val sources: Map[String, String] = files.valuesIterator.map { file =>
    file.toPath.normalize.toUri.toASCIIString -> file.content.replace("\r\n", "\n")
  }.toMap

  def location(info: TypeInfo, id: PIdnNode): Option[Location] = for {
    start <- info.tree.root.positions.positions.getStart(id)
    file <- files.get(start.source.name)
    // ANTLR counts code points, while JVM strings and LSP use UTF-16.
    point <- start.source.positionToOffset(start)
    parsed = start.source.content
    offset = parsed.offsetByCodePoints(0, point)
    if parsed.startsWith(id.name, offset)
    original <- if (parsed == file.content) Some(offset)
                else offsets.getOrElseUpdate(file.name, align(parsed, file.content)).get(offset)
    if file.content.startsWith(id.name, original)
  } yield {
    val pos = file.offsetToPosition(original)
    val from = new Position(pos.line - 1, pos.column - 1)
    val to = new Position(from.getLine, from.getCharacter + id.name.length)
    new Location(file.toPath.normalize.toUri.toASCIIString, new Range(from, to))
  }

  // Gobrafier can move text across lines. Align unchanged words and punctuation
  // with the parser's original input without duplicating its rewrite rules.
  private def align(parsed: String, original: String): Map[Int, Int] = {
    val token = """[\p{L}\p{N}_]+|\S""".r
    val before = token.findAllMatchIn(parsed).toVector
    val after = token.findAllMatchIn(original).toVector
    val diff = DiffUtils.diff(before.map(_.matched).asJava, after.map(_.matched).asJava,
      new MyersDiffWithLinearSpace[String](), null, true)
    val equal = diff.getDeltas.asScala.iterator.filter(_.getType == DeltaType.EQUAL)
    equal.flatMap { delta =>
      (0 until delta.getSource.size).map { i =>
        before(delta.getSource.getPosition + i).start -> after(delta.getTarget.getPosition + i).start
      }
    }.toMap
  }
}

serve()
