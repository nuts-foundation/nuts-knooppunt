package conformance

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// pagesDir holds the IG pages with the requirement tables, relative to this package.
var pagesDir = filepath.Join("..", "..", "ig", "input", "pagecontent")

// requirementRow is a row of a requirement table: | ID | Requirement | Level | Test | Source |.
var requirementRow = regexp.MustCompile(`^\|\s*((?:GEN|QD|AD|PIP)-[A-Z]?\d+)\s*\|`)

// requirementTest is the name of a test of a requirement: Test_<ID without the hyphen>_<description>.
var requirementTest = regexp.MustCompile(`^Test_([A-Z]+\d+)_[A-Za-z0-9]+$`)

type requirement struct {
	id, level, test, page string
}

// readCatalogue reads the requirement tables from the IG pages.
func readCatalogue(t *testing.T) map[string]requirement {
	t.Helper()
	pages, err := filepath.Glob(filepath.Join(pagesDir, "*.md"))
	require.NoError(t, err)
	require.NotEmpty(t, pages, "no IG pages in %s", pagesDir)
	catalogue := map[string]requirement{}
	for _, page := range pages {
		data, err := os.ReadFile(page)
		require.NoError(t, err)
		for n, line := range strings.Split(string(data), "\n") {
			match := requirementRow.FindStringSubmatch(line)
			if match == nil {
				continue
			}
			// A | inside a cell is escaped as \|.
			cells := strings.Split(strings.ReplaceAll(strings.Trim(strings.TrimSpace(line), "|"), `\|`, "\x00"), "|")
			require.Len(t, cells, 5, "%s:%d: a requirement row has the columns ID, Requirement, Level, Test and Source", page, n+1)
			req := requirement{
				id:    match[1],
				level: strings.TrimSpace(cells[2]),
				test:  strings.Trim(strings.TrimSpace(cells[3]), "*"),
				page:  filepath.Base(page),
			}
			_, duplicate := catalogue[req.id]
			require.False(t, duplicate, "%s:%d: %s is listed twice", page, n+1, req.id)
			require.Contains(t, []string{"SHALL", "SHOULD"}, req.level, "%s:%d: level of %s", page, n+1, req.id)
			require.Contains(t, []string{"A", "M"}, req.test, "%s:%d: test column of %s (A = automated, M = manual)", page, n+1, req.id)
			catalogue[req.id] = req
		}
	}
	return catalogue
}

// requirementTests returns the requirement tests in this package, by test code (QD02).
func requirementTests(t *testing.T) map[string][]string {
	t.Helper()
	files, err := parser.ParseDir(token.NewFileSet(), ".", nil, 0)
	require.NoError(t, err)
	tests := map[string][]string{}
	for _, pkg := range files {
		for _, file := range pkg.Files {
			for _, decl := range file.Decls {
				fn, ok := decl.(*ast.FuncDecl)
				if !ok || fn.Recv != nil || !strings.HasPrefix(fn.Name.Name, "Test_") {
					continue
				}
				match := requirementTest.FindStringSubmatch(fn.Name.Name)
				require.NotNil(t, match, "%s: a requirement test is named Test_<ID without hyphen>_<Description>", fn.Name.Name)
				tests[match[1]] = append(tests[match[1]], fn.Name.Name)
			}
		}
	}
	return tests
}

// TestCatalogue keeps the IG and the suite in step: every requirement marked A has a test, and every test
// belongs to a requirement marked A. It needs no server.
func TestCatalogue(t *testing.T) {
	catalogue := readCatalogue(t)
	tests := requirementTests(t)
	require.NotEmpty(t, catalogue)

	var ids []string
	for id := range catalogue {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	for _, id := range ids {
		req := catalogue[id]
		code := strings.ReplaceAll(id, "-", "")
		switch req.test {
		case "A":
			assert.NotEmpty(t, tests[code], "%s (%s) is marked A but has no test Test_%s_…", id, req.page, code)
		case "M":
			assert.Empty(t, tests[code], "%s (%s) is marked M but has a test; mark it A", id, req.page)
		}
	}
	known := map[string]bool{}
	for id := range catalogue {
		known[strings.ReplaceAll(id, "-", "")] = true
	}
	for code, names := range tests {
		assert.True(t, known[code], "%v refer to a requirement that isn't in the IG", names)
	}
}
