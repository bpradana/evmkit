package evmkit_test

import (
	"go/parser"
	"go/token"
	"strings"
	"testing"
)

func TestPackageDocumentationMatchesPublicAPI(t *testing.T) {
	file, err := parser.ParseFile(token.NewFileSet(), "doc.go", nil, parser.ParseComments|parser.PackageClauseOnly)
	if err != nil {
		t.Fatal(err)
	}

	if file.Doc == nil || !strings.HasPrefix(file.Doc.Text(), "Package evmkit ") || !strings.Contains(file.Doc.Text(), "WithSigner") {
		t.Fatalf("package documentation = %v", file.Doc)
	}
}
