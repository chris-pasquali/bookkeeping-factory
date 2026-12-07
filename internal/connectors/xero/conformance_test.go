package xero

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

func TestScopesAreTierBCOnly(t *testing.T) {
	c := NewFake()
	for _, scope := range c.RequestedScopes() {
		low := strings.ToLower(scope)
		for _, bad := range ForbiddenScopes {
			if strings.Contains(low, strings.ToLower(bad)) || strings.Contains(low, "lodge") || strings.Contains(low, "payment") {
				// accounting.transactions is allowed; paymentservices is not.
				if bad == "paymentservices" && !strings.Contains(low, "paymentservices") {
					continue
				}
				if strings.Contains(low, "lodge") || strings.Contains(low, "paymentservices") || strings.Contains(low, "payroll") {
					t.Fatalf("forbidden scope present: %s", scope)
				}
			}
		}
	}
	for _, s := range AllowedScopes {
		if strings.Contains(strings.ToLower(s), "lodge") {
			t.Fatalf("AllowedScopes must not include lodge: %s", s)
		}
	}
}

func TestNoTierAMethodsOnConnectorInterface(t *testing.T) {
	fset := token.NewFileSet()
	path := filepath.Join(".")
	pkgs, err := parser.ParseDir(fset, path, nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	for _, pkg := range pkgs {
		for _, file := range pkg.Files {
			ast.Inspect(file, func(n ast.Node) bool {
				iface, ok := n.(*ast.InterfaceType)
				if !ok {
					return true
				}
				for _, m := range iface.Methods.List {
					for _, name := range m.Names {
						for _, bad := range ForbiddenMethodNames {
							if strings.EqualFold(name.Name, bad) ||
								strings.Contains(strings.ToLower(name.Name), "lodge") ||
								strings.Contains(strings.ToLower(name.Name), "finalise") ||
								strings.Contains(strings.ToLower(name.Name), "finalize") ||
								(strings.HasPrefix(strings.ToLower(name.Name), "pay") && name.Name != "Payload") {
								t.Errorf("Tier A method on interface: %s", name.Name)
							}
						}
					}
				}
				return true
			})
		}
	}
}

func TestRepoHasNoLodgePayFinalisePaths(t *testing.T) {
	root := filepath.Join("..", "..", "..")
	banned := []string{
		"func (.*) Lodge",
		"func (.*) Finalise",
		"func (.*) Finalize",
		"SubmitBAS",
		"LockPeriod",
		"UpdateTaxSettings",
		"UpdatePayrollSettings",
	}
	err := filepath.Walk(root, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if info.IsDir() {
			base := info.Name()
			if base == ".git" || base == "node_modules" || base == "docs" || base == "vendor" {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") && !strings.HasSuffix(path, ".ts") && !strings.HasSuffix(path, ".tsx") {
			return nil
		}
		// Skip this conformance file itself when matching pattern names in strings.
		if strings.HasSuffix(path, "conformance_test.go") {
			return nil
		}
		b, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		content := string(b)
		scanned := content
		if strings.HasSuffix(path, "connector.go") {
			// The denylist names the forbidden identifiers. Scan the rest of the file.
			scanned = stripForbiddenList(content)
		}
		for _, pat := range banned {
			re, err := regexp.Compile(pat)
			if err != nil {
				t.Fatal(err)
			}
			if re.MatchString(scanned) {
				t.Errorf("%s matches forbidden pattern %s", path, pat)
			}
		}
		for _, id := range []string{"LodgeBAS", "LodgeSTP", "FinalisePeriod", "FinalizePeriod", "PayBill", "PayInvoice", "SubmitLodgement"} {
			if strings.Contains(content, id) {
				t.Errorf("%s contains Tier A identifier %s", path, id)
			}
		}
		// AllowedScopes / RequestedScopes must not request forbidden scopes.
		// Skip the denylist definition file's ForbiddenScopes slice itself.
		if strings.HasSuffix(path, "connector.go") {
			if req := extractStringSlice(content, "AllowedScopes"); len(req) > 0 {
				for _, s := range req {
					lowS := strings.ToLower(s)
					if strings.Contains(lowS, "lodge") || strings.Contains(lowS, "paymentservices") ||
						(strings.Contains(lowS, "payroll") && !strings.Contains(lowS, "read")) {
						t.Errorf("%s AllowedScopes contains forbidden scope %q", path, s)
					}
				}
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range AllowedScopes {
		if strings.Contains(strings.ToLower(s), "bankfeeds") {
			t.Fatalf("AllowedScopes contains bankfeeds: %s", s)
		}
	}
	for _, s := range NewFake().RequestedScopes() {
		if strings.Contains(strings.ToLower(s), "bankfeeds") {
			t.Fatalf("requested scopes contain bankfeeds: %s", s)
		}
	}
}

func stripForbiddenList(src string) string {
	start := strings.Index(src, "ForbiddenMethodNames")
	if start < 0 {
		return src
	}
	rest := src[start:]
	end := strings.Index(rest, "}")
	if end < 0 {
		return src
	}
	return src[:start] + rest[end+1:]
}

func extractStringSlice(src, name string) []string {
	idx := strings.Index(src, name+" = []string{")
	if idx < 0 {
		return nil
	}
	rest := src[idx:]
	end := strings.Index(rest, "}")
	if end < 0 {
		return nil
	}
	block := rest[:end]
	var out []string
	for _, line := range strings.Split(block, "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, `"`) {
			line = strings.Trim(line, `",`)
			out = append(out, line)
		}
	}
	return out
}
