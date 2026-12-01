package recipe

import (
	"context"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"unicode/utf8"

	"github.com/dop251/goja"
	"github.com/dop251/goja/ast"
	"github.com/dop251/goja/parser"
	"github.com/evanw/esbuild/pkg/api"
)

func compileModule(ctx context.Context, path string) (*goja.Program, error) {
	plugin := api.Plugin{Name: "quack", Setup: func(build api.PluginBuild) {
		build.OnResolve(api.OnResolveOptions{Filter: `^quack$`}, func(args api.OnResolveArgs) (api.OnResolveResult, error) {
			return api.OnResolveResult{Path: "quack", Namespace: "quack"}, nil
		})
		build.OnLoad(api.OnLoadOptions{Filter: `.*`, Namespace: "quack"}, func(args api.OnLoadArgs) (api.OnLoadResult, error) {
			contents := "module.exports = __quack"
			return api.OnLoadResult{Contents: &contents, Loader: api.LoaderJS}, nil
		})
		build.OnLoad(api.OnLoadOptions{Filter: `\.[cm]?[jt]sx?$`, Namespace: "file"}, func(args api.OnLoadArgs) (api.OnLoadResult, error) {
			contents, err := os.ReadFile(args.Path)
			if err != nil {
				return api.OnLoadResult{}, err
			}
			if !utf8.Valid(contents) {
				return api.OnLoadResult{}, fmt.Errorf("%s: source must be valid UTF-8", args.Path)
			}
			return api.OnLoadResult{}, nil
		})
	}}
	builder, err := api.Context(api.BuildOptions{
		EntryPoints: []string{path}, AbsWorkingDir: filepath.Dir(path), Bundle: true,
		Format: api.FormatIIFE, Platform: api.PlatformNeutral, Target: api.ES2020,
		Supported: map[string]bool{"async-generator": true}, Sourcemap: api.SourceMapInline,
		Plugins: []api.Plugin{plugin}, LogLevel: api.LogLevelSilent,
	})
	if err != nil {
		return nil, &Diagnostic{File: path, Message: "cannot bundle TypeScript", Cause: err}
	}
	defer builder.Dispose()
	stop := context.AfterFunc(ctx, builder.Cancel)
	result := builder.Rebuild()
	stop()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if len(result.Errors) > 0 {
		message := result.Errors[0]
		diagnostic := &Diagnostic{File: path, Message: message.Text}
		if at := message.Location; at != nil {
			diagnostic.File = at.File
			if !filepath.IsAbs(diagnostic.File) {
				diagnostic.File = filepath.Join(filepath.Dir(path), at.File)
			}
			diagnostic.Line = at.Line
			diagnostic.Column = at.Column + 1
		}
		return nil, diagnostic
	}
	code := string(result.OutputFiles[0].Contents)
	tree, parseErr := synchronousCode(path, code)
	if parseErr != nil {
		return nil, &Diagnostic{File: path, Message: "invalid synchronous recipe module", Cause: parseErr}
	}
	program, compileErr := goja.CompileAST(tree, false)
	if compileErr != nil {
		return nil, &Diagnostic{File: path, Message: "cannot compile recipe module", Cause: compileErr}
	}
	return program, nil
}

func synchronousCode(path string, code string) (*ast.Program, error) {
	program, err := parser.ParseFile(nil, (&url.URL{Scheme: "file", Path: path}).String(), code, 0)
	if err != nil {
		return nil, err
	}
	var visit func(reflect.Value) error
	visit = func(value reflect.Value) error {
		if value.Kind() == reflect.Interface {
			if value.IsNil() {
				return nil
			}
			return visit(value.Elem())
		}
		if value.Kind() == reflect.Pointer {
			if value.IsNil() {
				return nil
			}
			var async bool
			switch node := value.Interface().(type) {
			case *ast.FunctionLiteral:
				async = node.Async || node.Generator
			case *ast.ArrowFunctionLiteral:
				async = node.Async
			case *ast.AwaitExpression:
				async = true
			case *ast.ForOfStatement:
				async = node.Await
			}
			if async {
				node := value.Interface().(ast.Node)
				// The async keyword can be unmapped in esbuild output. The end
				// of the expression maps to the same original function reliably.
				at := program.File.Position(int(node.Idx1()) - 1 - program.File.Base())
				return fmt.Errorf(
					"%s:%d:%d: async/await and generators are not supported; recipes must run synchronously",
					at.Filename,
					at.Line,
					at.Column,
				)
			}
			// Source-file metadata is not part of the syntax tree.
			if value.Elem().Type().PkgPath() != reflect.TypeFor[ast.Program]().PkgPath() {
				return nil
			}
			return visit(value.Elem())
		}
		switch value.Kind() {
		case reflect.Struct:
			for i := 0; i < value.NumField(); i++ {
				if err := visit(value.Field(i)); err != nil {
					return err
				}
			}
		case reflect.Slice:
			for i := 0; i < value.Len(); i++ {
				if err := visit(value.Index(i)); err != nil {
					return err
				}
			}
		}
		return nil
	}
	return program, visit(reflect.ValueOf(program))
}
