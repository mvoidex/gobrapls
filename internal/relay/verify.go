package relay

import (
	"bufio"
	"go/build"
	"go/parser"
	"go/token"
	"log/slog"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

type fileData struct {
	URI string `json:"fileUri"`
}

type verification struct {
	files      []fileData
	moduleName string
	includes   []string
}

func savedPath(msg message) string {
	params, _ := msg["params"].(message)
	doc, _ := params["textDocument"].(message)
	uri, _ := doc["uri"].(string)
	u, err := url.Parse(uri)
	if err != nil || u.Scheme != "file" || (u.Host != "" && u.Host != "localhost") || !filepath.IsAbs(u.Path) {
		return ""
	}
	if ext := filepath.Ext(u.Path); ext != ".go" && ext != ".gobra" {
		return ""
	}
	return filepath.Clean(u.Path)
}

func packageName(path string) string {
	file, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.PackageClauseOnly)
	if err != nil {
		return ""
	}
	return file.Name.Name
}

func isTest(name string) bool {
	return strings.HasSuffix(strings.TrimSuffix(name, filepath.Ext(name)), "_test")
}

func packageToVerify(saved string) (verification, error) {
	dir := filepath.Dir(saved)
	entries, err := os.ReadDir(dir)
	if err != nil {
		return verification{}, err
	}
	name := packageName(saved)
	// Always submit the saved file, including a file with a broken package
	// clause, so Gobra can report its parser diagnostics.
	toURI := func(path string) fileData { return fileData{(&url.URL{Scheme: "file", Path: path}).String()} }
	check := verification{files: []fileData{toURI(saved)}}
	buildContext := build.Default
	buildContext.BuildTags = append(buildContext.BuildTags, "gobra")
	for _, entry := range entries {
		path := filepath.Join(dir, entry.Name())
		ext := filepath.Ext(path)
		if path == saved || name == "" || !entry.Type().IsRegular() || (ext != ".go" && ext != ".gobra") {
			continue
		}
		if isTest(path) && !isTest(saved) {
			continue
		}
		if ext == ".go" {
			if match, err := buildContext.MatchFile(dir, entry.Name()); err == nil && !match {
				continue
			}
		}
		if packageName(path) == name {
			check.files = append(check.files, toURI(path))
		}
	}
	slices.SortFunc(check.files, func(a, b fileData) int { return strings.Compare(a.URI, b.URI) })
	check.moduleName, check.includes = moduleFor(dir)
	return check, nil
}

// Use the nearest Go module as Gobra's import root, including in workspaces
// containing multiple modules. For standalone packages, preserve the editor's
// working directory as an import root even though the JVM has a private cwd.
func moduleFor(dir string) (string, []string) {
	packageDir := dir
	for {
		f, err := os.Open(filepath.Join(dir, "go.mod"))
		if err == nil {
			defer func() { _ = f.Close() }()
			scanner := bufio.NewScanner(f)
			for scanner.Scan() {
				line, _, _ := strings.Cut(scanner.Text(), "//")
				fields := strings.Fields(line)
				if len(fields) == 2 && fields[0] == "module" {
					name := fields[1]
					if unquoted, err := strconv.Unquote(name); err == nil {
						name = unquoted
					}
					return name, moduleIncludes(dir)
				}
			}
			if err := scanner.Err(); err != nil {
				slog.Warn("Cannot read module path from go.mod", "path", f.Name(), "error", err)
			}
			break
		}
		parent := filepath.Dir(dir)
		if !os.IsNotExist(err) || parent == dir {
			break
		}
		dir = parent
	}
	roots := []string{packageDir}
	if cwd, err := os.Getwd(); err == nil && cwd != packageDir {
		roots = append(roots, cwd)
	}
	return "", roots
}

func moduleIncludes(root string) []string {
	roots := []string{root}
	specs := filepath.Join(root, "specs")
	if info, err := os.Stat(specs); err == nil && info.IsDir() {
		roots = append(roots, specs)
	}
	return roots
}

func (v verification) request(z3, boogie string) message {
	return message{
		"jsonrpc": "2.0", "id": verifyID, "method": "gobraServer/verify",
		"params": message{
			"fileData": v.files, "isolate": []any{},
			"z3Executable": z3, "boogieExecutable": boogie,
			"gobraSettings": message{
				"backend": "SILICON", "serverMode": true, "logLevel": "OFF",
				"moduleName": v.moduleName, "includeDirs": v.includes,
				"debug": false, "eraseGhost": false, "goify": false, "unparse": false,
				"printInternal": false, "printViper": false, "parseOnly": false,
			},
		},
	}
}
