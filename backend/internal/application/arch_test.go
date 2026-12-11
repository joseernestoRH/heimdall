package application_test

import (
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDomainAndApplicationImportBoundaries(t *testing.T) {
	roots := []string{
		filepath.Join("..", "domain"),
		filepath.Join("."),
	}

	forbidden := []string{
		"net/http",
		"database/sql",
		"github.com/aws/",
		"github.com/aws/aws-sdk-go",
		"github.com/aws/aws-sdk-go-v2",
		"github.com/go-chi/",
		"github.com/gin-gonic/",
		"github.com/labstack/echo",
		"github.com/gofiber/",
		"k8s.io/",
		"github.com/openshift/",
		"github.com/kubernetes/",
		"go.mongodb.org/",
		"github.com/lib/pq",
		"github.com/jackc/pgx",
	}

	fset := token.NewFileSet()
	for _, root := range roots {
		err := filepath.Walk(root, func(path string, info os.FileInfo, err error) error {
			if err != nil {
				return err
			}
			if info.IsDir() || !strings.HasSuffix(path, ".go") {
				return nil
			}

			file, parseErr := parser.ParseFile(fset, path, nil, parser.ImportsOnly)
			if parseErr != nil {
				t.Errorf("parse %s: %v", path, parseErr)
				return nil
			}
			for _, imp := range file.Imports {
				value := strings.Trim(imp.Path.Value, `"`)
				for _, banned := range forbidden {
					if value == banned || strings.HasPrefix(value, banned) {
						t.Errorf("%s imports forbidden package %s", path, value)
					}
				}
			}
			return nil
		})
		if err != nil {
			t.Fatalf("walk %s: %v", root, err)
		}
	}
}
