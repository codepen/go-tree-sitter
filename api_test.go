package sitter

import (
	"bytes"
	"context"
	"flag"
	"go/ast"
	"go/parser"
	"go/printer"
	"go/token"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

var updateAPI = flag.Bool("update-api", false, "rewrite testdata/api.golden from the current source")

// TestPublicAPI fails when an exported declaration of this package is added,
// removed or changes signature. After an intended change run:
//
//	go test -run TestPublicAPI -update-api .
func TestPublicAPI(t *testing.T) {
	const golden = "testdata/api.golden"

	files, err := filepath.Glob("*.go")
	require.NoError(t, err)

	fset := token.NewFileSet()
	var decls []string
	for _, name := range files {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		f, err := parser.ParseFile(fset, name, nil, 0)
		require.NoError(t, err)

		ast.FileExports(f) // drops unexported declarations, fields and methods
		for _, d := range f.Decls {
			switch d := d.(type) {
			case *ast.FuncDecl:
				d.Body = nil
			case *ast.GenDecl:
				if d.Tok == token.IMPORT {
					continue
				}
			}
			var b bytes.Buffer
			require.NoError(t, printer.Fprint(&b, fset, d))
			decls = append(decls, b.String())
		}
	}
	sort.Strings(decls)
	got := strings.Join(decls, "\n\n") + "\n"

	if *updateAPI {
		require.NoError(t, os.MkdirAll(filepath.Dir(golden), 0o755))
		require.NoError(t, os.WriteFile(golden, []byte(got), 0o644))
	}

	want, err := os.ReadFile(golden)
	require.NoError(t, err)
	require.Equal(t, string(want), got, "exported API changed; if intended, rerun with -update-api")
}

// The tests below pin the behaviour of the parts of the Go API that are
// implemented in this package rather than by the tree-sitter runtime
// (cancellation, operation limit, symbol types), so a runtime upgrade cannot
// silently change them.

func sumOf(n int) []byte {
	items := make([]string, n)
	for i := range items {
		items[i] = "1"
	}
	return []byte(strings.Join(items, " + "))
}

func TestParseInputCtxCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	code := sumOf(10000)

	parser := NewParser()
	parser.SetLanguage(getTestGrammar())
	tree, err := parser.ParseInputCtx(ctx, nil, Input{
		Encoding: InputEncodingUTF8,
		Read: func(offset uint32, _ Point) []byte {
			if offset >= uint32(len(code)) {
				return nil
			}
			cancel()
			time.Sleep(10 * time.Millisecond) // let the cancellation reach the parser
			return code[offset:]
		},
	})
	require.ErrorIs(t, err, context.Canceled)
	require.Nil(t, tree)

	// a cancelled parse must not leak into the next one
	tree, err = parser.ParseCtx(context.Background(), nil, []byte("1 + 1"))
	require.NoError(t, err)
	require.Equal(t, "(expression (sum left: (expression (number)) right: (expression (number))))", tree.RootNode().String())
}

func TestOperationLimitResume(t *testing.T) {
	code := sumOf(10000)
	want, err := ParseCtx(context.Background(), code, getTestGrammar())
	require.NoError(t, err)

	parser := NewParser()
	parser.SetLanguage(getTestGrammar())
	parser.SetOperationLimit(10)
	input := Input{Encoding: InputEncodingUTF8, Read: func(offset uint32, _ Point) []byte {
		if offset >= uint32(len(code)) {
			return nil
		}
		return code[offset:]
	}}
	tree, err := parser.ParseInputCtx(context.Background(), nil, input)
	require.ErrorIs(t, err, ErrOperationLimit)
	require.Nil(t, tree)

	// parsing the same input again resumes where the limit stopped it
	parser.SetOperationLimit(0)
	tree, err = parser.ParseCtx(context.Background(), nil, code)
	require.NoError(t, err)
	require.Equal(t, want.String(), tree.RootNode().String())

	// after Reset the parser starts from scratch
	parser.SetOperationLimit(10)
	_, err = parser.ParseCtx(context.Background(), nil, code)
	require.ErrorIs(t, err, ErrOperationLimit)
	parser.Reset()
	parser.SetOperationLimit(-1) // negative has always meant "no limit"
	require.Equal(t, -1, parser.OperationLimit())
	tree, err = parser.ParseCtx(context.Background(), nil, []byte("1 + 1"))
	require.NoError(t, err)
	require.Equal(t, uint32(5), tree.RootNode().EndByte())
	require.False(t, tree.RootNode().HasError())
}

func TestSymbolTypesStayInGoEnum(t *testing.T) {
	lang := getTestGrammar()
	seen := map[SymbolType]bool{}
	for s := uint32(0); s < lang.SymbolCount(); s++ {
		typ := lang.SymbolType(Symbol(s))
		require.LessOrEqual(t, typ, SymbolTypeAuxiliary, lang.SymbolName(Symbol(s)))
		seen[typ] = true
	}
	require.Len(t, seen, 3)
}
