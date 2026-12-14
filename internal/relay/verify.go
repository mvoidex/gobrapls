package relay

import (
	"context"
	"log/slog"
	"net/url"
	"path/filepath"
	"slices"

	"gobrapls/internal/gobra"
)

func (s *session) verifyOnSave(ctx context.Context, params message) error {
	if s.stopping {
		return nil
	}
	path := savedPath(params)
	if path == "" {
		return nil
	}
	pkg, err := gobra.PackageForFile(ctx, path)
	if err != nil {
		slog.Error("Cannot collect package files", "file", path, "error", err)
		return nil
	}
	if len(pkg.Files) == 0 {
		return nil
	}
	return s.scheduleVerification(pkg)
}

func (s *session) finishVerification(reply message) error {
	s.verifying = false
	if rpcErr := reply["error"]; rpcErr != nil {
		slog.Error("Gobra verification request failed", "error", rpcErr)
	}
	return s.startNext()
}

// A save during an active check can queue one follow-up for the same files.
func (s *session) scheduleVerification(pkg gobra.Package) error {
	alreadyQueued := slices.ContainsFunc(s.pending, func(queued gobra.Package) bool {
		return slices.Equal(queued.Files, pkg.Files)
	})
	if !alreadyQueued {
		s.pending = append(s.pending, pkg)
	}
	return s.startNext()
}

func (s *session) startNext() error {
	if s.verifying || s.stopping || len(s.pending) == 0 {
		return nil
	}
	pkg := s.pending[0]
	s.pending = s.pending[1:]
	s.verifying = true
	return writeMessage(s.server, verifyRequest(pkg, s.z3, s.boogie))
}

func savedPath(params message) string {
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
