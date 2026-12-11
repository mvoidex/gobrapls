(identifier) @variable
(field_identifier) @property
(type_identifier) @type
(package_identifier) @namespace

(const_spec name: (identifier) @constant)
(function_declaration name: (identifier) @function)
(method_declaration name: (field_identifier) @function.method)
(fpredicate_decl name: (identifier) @function)
(mpredicate_decl name: (identifier) @function.method)
(call_expression function: (identifier) @function)
(call_expression function: (selector_expression field: (field_identifier) @function.method))
(call_expression
  function: (identifier) @function.builtin
  (#any-of? @function.builtin
    "acc" "old" "before" "low" "lowContext" "typeOf" "isComparable" "some" "get"
    "append" "cap" "clear" "close" "complex" "copy" "delete" "imag" "len" "make"
    "max" "min" "new" "panic" "print" "println" "real" "recover"))

; The grammar also emits identifiers for some Gobra keywords, e.g. pred in pred().
([(identifier) (type_identifier)] @keyword
  (#any-of? @keyword
    "pred" "predicate" "proof" "as" "refute" "by" "contra" "asserting" "share"
    "shared" "exclusive" "axiom" "elem" "dup" "pkgInvariant" "importRequires"
    "mayInit" "atomic" "critical" "opensInvariants" "friendPkg" "rel"))

[
  "break" "case" "chan" "const" "continue" "default" "defer" "else" "fallthrough"
  "for" "func" "go" "goto" "if" "import" "interface" "map" "package" "range"
  "return" "select" "struct" "switch" "type" "var"
  "adt" "apply" "assert" "assume" "decreases" "ensures" "exhale" "exists"
  "fold" "forall" "ghost" "implements" "in" "inhale" "initEnsures" "invariant"
  "let" "match" "opaque" "outline" "pred" "preserves" "pure" "requires"
  "reveal" "trusted" "unfold" "unfolding" "with"
] @keyword

[
  "!" "!=" "!==" "#" "%" "%=" "&" "&&" "&=" "&^" "&^=" "*" "*=" "+" "++"
  "+=" "-" "--" "--*" "--*=" "-=" "..." "/" "/=" ":=" "<" "<-" "<<" "<<="
  "<=" "=" "==" "===" "==>" ">" ">=" ">>" ">>=" "?" "^" "^=" "|" "|=" "||"
  "~" "intersection" "setminus" "subset" "union"
] @operator

[(true) (false) (iota) (nil)] @constant.builtin
[(int_literal) (float_literal) (imaginary_literal)] @number
[(interpreted_string_literal) (raw_string_literal) (rune_literal)] @string
(escape_sequence) @string.escape
(comment) @comment
