package relay

import (
	"net/url"
	"path/filepath"

	"gobrapls/internal/gobra"
)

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

func verifyRequest(pkg gobra.Package, z3, boogie string) message {
	files := make([]message, 0, len(pkg.Files))
	for _, path := range pkg.Files {
		uri := (&url.URL{Scheme: "file", Path: path}).String()
		files = append(files, message{"fileUri": uri})
	}
	return message{
		"jsonrpc": "2.0", "id": verifyID, "method": "gobraServer/verify",
		"params": message{
			"fileData": files, "isolate": []any{},
			"z3Executable": z3, "boogieExecutable": boogie,
			"gobraSettings": message{
				"backend": "SILICON", "serverMode": true, "logLevel": "OFF",
				"moduleName": pkg.ModuleName, "includeDirs": pkg.IncludeDirs,
				"debug": false, "eraseGhost": false, "goify": false, "unparse": false,
				"printInternal": false, "printViper": false, "parseOnly": false,
			},
		},
	}
}
