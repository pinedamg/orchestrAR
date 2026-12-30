package golang

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/pinedamg/orchestrAR/internal/core/domain"
)

const (
	rulePorcelainTrimSpace = "go:porcelain-trimspace"
	ruleANSISprintfPad     = "go:ansi-sprintf-pad"
	ruleMutexBlockingIO    = "go:mutex-blocking-io"
)

var sprintfWidthStringRe = regexp.MustCompile(`%-?[0-9]+(?:\.[0-9]+)?s`)

var blockingPkgCalls = map[string]map[string]bool{
	"http":     {"Get": true, "Post": true, "PostForm": true, "Head": true},
	"filepath": {"Walk": true, "WalkDir": true},
	"exec":     {"Command": true, "CommandContext": true},
}

// runGoASTRules runs fast, zero-dependency Go AST guardrails on non-test virtual files.
func runGoASTRules(vf domain.VirtualFile) domain.Decision {
	if strings.HasSuffix(vf.Path, "_test.go") {
		return domain.AllowDecision(AdapterName)
	}
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, vf.Path, vf.Content, 0)
	if err != nil {
		return domain.AllowDecision(AdapterName)
	}
	baseName := filepath.Base(vf.Path)
	var results []domain.Decision
	results = append(results, checkPorcelainTrimSpace(fset, file, baseName)...)
	results = append(results, checkANSISprintfPad(fset, file, baseName)...)
	results = append(results, checkMutexBlockingIO(fset, file, baseName)...)
	return domain.MergeDecisions(results)
}

func forEachFuncBody(file *ast.File, fn func(body *ast.BlockStmt)) {
	ast.Inspect(file, func(n ast.Node) bool {
		switch node := n.(type) {
		case *ast.FuncDecl:
			if node.Body != nil {
				fn(node.Body)
			}
		case *ast.FuncLit:
			if node.Body != nil {
				fn(node.Body)
			}
		}
		return true
	})
}

func inspectWithoutNestedFuncs(root ast.Node, fn func(ast.Node) bool) {
	ast.Inspect(root, func(n ast.Node) bool {
		if _, isLit := n.(*ast.FuncLit); isLit {
			return false
		}
		return fn(n)
	})
}

func checkPorcelainTrimSpace(fset *token.FileSet, file *ast.File, baseName string) []domain.Decision {
	var out []domain.Decision
	forEachFuncBody(file, func(body *ast.BlockStmt) {
		hasPorcelain := false
		outputVars := make(map[string]bool)
		inspectWithoutNestedFuncs(body, func(n ast.Node) bool {
			if val, ok := unquotedStringLit(n); ok && (val == "--porcelain" || strings.HasPrefix(val, "--porcelain=")) {
				hasPorcelain = true
			}
			if assign, ok := n.(*ast.AssignStmt); ok && len(assign.Rhs) > 0 && len(assign.Lhs) > 0 {
				if call, ok := assign.Rhs[0].(*ast.CallExpr); ok {
					if sel, ok := call.Fun.(*ast.SelectorExpr); ok && (sel.Sel.Name == "Output" || sel.Sel.Name == "CombinedOutput") {
						if id, ok := assign.Lhs[0].(*ast.Ident); ok && id.Name != "_" {
							outputVars[id.Name] = true
						}
					}
				}
			}
			return true
		})
		if !hasPorcelain {
			return
		}
		inspectWithoutNestedFuncs(body, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}
			splitTrim := isStringsCall(call, "Split") && len(call.Args) >= 2 &&
				isStringsCall(call.Args[0], "TrimSpace") && isStringLitValue(call.Args[1], "\n")
			directTrim := isStringsCall(call, "TrimSpace") && len(call.Args) == 1 &&
				(isStringConversion(call.Args[0]) || isIdentIn(call.Args[0], outputVars))
			if splitTrim || directTrim {
				line := fset.Position(call.Pos()).Line
				msg := fmt.Sprintf("%s:%d: strings.TrimSpace strips leading git status --porcelain column; use strings.TrimRight(string(out), \"\\r\\n\")", baseName, line)
				out = append(out, domain.DenyDecision(rulePorcelainTrimSpace, msg))
				if splitTrim {
					return false
				}
			}
			return true
		})
	})
	return out
}

func checkANSISprintfPad(fset *token.FileSet, file *ast.File, baseName string) []domain.Decision {
	var out []domain.Decision
	ast.Inspect(file, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok || !isPkgCall(call, "fmt", "Sprintf") || len(call.Args) < 2 {
			return true
		}
		fmtStr, ok := unquotedStringLit(call.Args[0])
		if !ok || !sprintfWidthStringRe.MatchString(fmtStr) {
			return true
		}
		for _, arg := range call.Args[1:] {
			if exprHasANSISource(arg) {
				line := fset.Position(call.Pos()).Line
				msg := fmt.Sprintf("%s:%d: fmt.Sprintf width-padding breaks ANSI alignment on .Render() output; use lipgloss.NewStyle().Width(N).Render(...)", baseName, line)
				out = append(out, domain.DenyDecision(ruleANSISprintfPad, msg))
				break
			}
		}
		return true
	})
	return out
}

func exprHasANSISource(expr ast.Expr) bool {
	found := false
	ast.Inspect(expr, func(n ast.Node) bool {
		if found {
			return false
		}
		if call, ok := n.(*ast.CallExpr); ok {
			if sel, ok := call.Fun.(*ast.SelectorExpr); ok && sel.Sel.Name == "Render" {
				found = true
				return false
			}
		}
		if val, ok := unquotedStringLit(n); ok && (strings.Contains(val, "\x1b[") || strings.Contains(val, "\033[")) {
			found = true
			return false
		}
		return true
	})
	return found
}

func checkMutexBlockingIO(fset *token.FileSet, file *ast.File, baseName string) []domain.Decision {
	var out []domain.Decision
	forEachFuncBody(file, func(body *ast.BlockStmt) {
		held := make(map[string]bool)
		for _, stmt := range body.List {
			if recv, kind := lockOpFromStmt(stmt); kind != "" {
				if kind == "lock" {
					held[recv] = true
				} else {
					delete(held, recv)
				}
				continue
			}
			if len(held) == 0 {
				continue
			}
			inspectWithoutNestedFuncs(stmt, func(n ast.Node) bool {
				call, ok := n.(*ast.CallExpr)
				if !ok {
					return true
				}
				if name := blockingCallName(call); name != "" {
					line := fset.Position(call.Pos()).Line
					msg := fmt.Sprintf("%s:%d: blocking call %s while mutex is held; copy state, unlock, then perform I/O", baseName, line, name)
					out = append(out, domain.DenyDecision(ruleMutexBlockingIO, msg))
				}
				return true
			})
		}
	})
	return out
}

func lockOpFromStmt(stmt ast.Stmt) (recv, kind string) {
	es, ok := stmt.(*ast.ExprStmt)
	if !ok {
		return "", ""
	}
	call, ok := es.X.(*ast.CallExpr)
	if !ok || len(call.Args) != 0 {
		return "", ""
	}
	sel, ok := call.Fun.(*ast.SelectorExpr)
	if !ok {
		return "", ""
	}
	switch sel.Sel.Name {
	case "Lock", "RLock":
		return exprKey(sel.X), "lock"
	case "Unlock", "RUnlock":
		return exprKey(sel.X), "unlock"
	}
	return "", ""
}

func blockingCallName(call *ast.CallExpr) string {
	sel, ok := call.Fun.(*ast.SelectorExpr)
	if !ok {
		return ""
	}
	recv := exprKey(sel.X)
	if funcs, ok := blockingPkgCalls[recv]; ok && funcs[sel.Sel.Name] {
		return recv + "." + sel.Sel.Name
	}
	if sel.Sel.Name == "Do" && (strings.Contains(strings.ToLower(recv), "http") || strings.Contains(strings.ToLower(recv), "client")) {
		return recv + ".Do"
	}
	return ""
}

func exprKey(expr ast.Expr) string {
	switch e := expr.(type) {
	case *ast.Ident:
		return e.Name
	case *ast.SelectorExpr:
		return exprKey(e.X) + "." + e.Sel.Name
	}
	return ""
}

func isPkgCall(call *ast.CallExpr, pkg, fn string) bool {
	sel, ok := call.Fun.(*ast.SelectorExpr)
	if !ok || sel.Sel.Name != fn {
		return false
	}
	id, ok := sel.X.(*ast.Ident)
	return ok && id.Name == pkg
}

func isStringsCall(expr ast.Expr, fn string) bool {
	call, ok := expr.(*ast.CallExpr)
	return ok && isPkgCall(call, "strings", fn)
}

func isStringConversion(expr ast.Expr) bool {
	call, ok := expr.(*ast.CallExpr)
	if !ok || len(call.Args) != 1 {
		return false
	}
	id, ok := call.Fun.(*ast.Ident)
	return ok && id.Name == "string"
}

func isIdentIn(expr ast.Expr, m map[string]bool) bool {
	id, ok := expr.(*ast.Ident)
	return ok && m[id.Name]
}

func unquotedStringLit(n ast.Node) (string, bool) {
	lit, ok := n.(*ast.BasicLit)
	if !ok || lit.Kind != token.STRING {
		return "", false
	}
	val, err := strconv.Unquote(lit.Value)
	return val, err == nil
}

func isStringLitValue(expr ast.Expr, want string) bool {
	val, ok := unquotedStringLit(expr)
	return ok && val == want
}
