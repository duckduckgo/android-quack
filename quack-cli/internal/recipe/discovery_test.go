package recipe_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/duckduckgo/android-quack/quack-cli/internal/domain"
	"github.com/duckduckgo/android-quack/quack-cli/internal/recipe"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestDiscoveryRegistersStarterWithoutExecutingHandler(t *testing.T) {
	path := sourceFile(t, t.TempDir(), "recipes.ts", recipe.Starter(false))

	program, err := recipe.Load(context.Background(), declarations(path))

	require.NoError(t, err)
	entries := program.Catalog().All()
	require.Len(t, entries, 1)
	assert.Equal(t, "starter.project", entries[0].ID().Name())
	assert.Contains(t, entries[0].Source(), path+":")
	assert.Contains(t, recipe.EditorTypes(), "recipe<const P")
	assert.Contains(t, recipe.EditorTypes(), "): void")
}

func TestDiscoveryPreservesNativeDefaultsAndSharedMetadata(t *testing.T) {
	path := sourceFile(t, t.TempDir(), "recipes.ts", `import q from 'quack'
 q.recipe({id:'entry', description:'Example', params:{
  id:{type:'bigint',default:123456789012345678901234567890n},
  ratio:{type:'number',default:-0},
  title:{type:'string',required:true,env:'TITLE',hints:['one','']},
  mode:{type:'enum',choices:['first','second'],default:'FIRST'},
  tags:{type:'string_list',default:[]},
  enabled:{type:'boolean',default:false}
 },run(){throw new Error('must not execute')}})`)

	program, err := recipe.Load(context.Background(), declarations(path))

	require.NoError(t, err)
	entry, err := program.Catalog().Lookup("entry", domain.RecipeKind)
	require.NoError(t, err)
	parameters := entry.Parameters()
	require.Len(t, parameters, 6)
	assert.Equal(t, domain.BigIntKind, parameters[0].Kind())
	value, ok := parameters[0].Default().AsBigInt()
	require.True(t, ok)
	assert.Equal(t, "123456789012345678901234567890", value.String())
	assert.Equal(t, domain.NumberKind, parameters[1].Kind())
	assert.Equal(t, "TITLE", parameters[2].Environment())
	assert.True(t, parameters[2].Required())
	assert.Equal(t, []string{"one", ""}, parameters[2].Hints())
	assert.Equal(t, []string{"first", "second"}, parameters[3].Choices())
}

func TestDiscoveryIncludesOnlySelectedModuleRegistrations(t *testing.T) {
	dir := t.TempDir()
	sourceFile(t, dir, "helper.ts", `import q from 'quack';q.recipe({id:'private',run(){}});export const name='public'`)
	path := sourceFile(t, dir, "recipes.ts", `import q from 'quack';import {name} from './helper';q.recipe({id:name,run(){}})`)

	program, err := recipe.Load(context.Background(), declarations(path))

	require.NoError(t, err)
	entries := program.Catalog().All()
	require.Len(t, entries, 1)
	assert.Equal(t, "public", entries[0].ID().Name())
	assert.Contains(t, entries[0].Source(), path+":")
}

func TestDiscoveryDeduplicatesCanonicalSources(t *testing.T) {
	dir := t.TempDir()
	path := sourceFile(t, dir, "recipes.ts", `import q from 'quack';q.recipe({id:'entry',run(){}})`)
	alias := filepath.Join(dir, "alias.ts")
	require.NoError(t, os.Symlink(path, alias))
	selected := declarations(path)
	selected[0].Patterns = append(selected[0].Patterns, alias, path)

	program, err := recipe.Load(context.Background(), selected)

	require.NoError(t, err)
	assert.Len(t, program.Catalog().All(), 1)
}

func TestDuplicateRecipeReportsBothSources(t *testing.T) {
	dir := t.TempDir()
	first := sourceFile(t, dir, "first.ts", `import q from 'quack';q.recipe({id:'entry',run(){}})`)
	second := sourceFile(t, dir, "second.ts", `import q from 'quack';q.recipe({id:'entry',run(){}})`)
	selected := declarations(first)
	selected[0].Patterns = append(selected[0].Patterns, second)

	_, err := recipe.Load(context.Background(), selected)

	require.Error(t, err)
	assert.Contains(t, err.Error(), first)
	assert.Contains(t, err.Error(), second)
}

func TestDiscoveryRejectsInvalidDeclarations(t *testing.T) {
	cases := []struct {
		name   string
		source string
	}{
		{"missing handler", `q.recipe({id:'entry'})`},
		{"missing id", `q.recipe({run(){}})`},
		{"null description", `q.recipe({id:'entry',description:null,run(){}})`},
		{"null default", `q.recipe({id:'entry',params:{id:{type:'bigint',default:null}},run(){}})`},
		{"unknown field", `q.recipe({id:'entry',extra:true,run(){}})`},
		{"old long", `q.recipe({id:'entry',params:{id:{type:'long'}},run(){}})`},
		{"fractional bigint default", `q.recipe({id:'entry',params:{id:{type:'bigint',default:1.5}},run(){}})`},
		{"bad enum default", `q.recipe({id:'entry',params:{mode:{type:'enum',choices:['a'],default:'b'}},run(){}})`},
		{"async", `q.recipe({id:'entry',async run(){}})`},
		{"generator", `q.recipe({id:'entry',*run(){yield 1}})`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			path := sourceFile(t, t.TempDir(), "recipes.ts", "import q from 'quack';"+tc.source)

			program, err := recipe.Load(context.Background(), declarations(path))

			require.Error(t, err)
			assert.Nil(t, program)
		})
	}
}

func TestCaughtInitializationEffectsStillFailDiscovery(t *testing.T) {
	effects := []string{
		"q.log('bad')",
		"q.host.exec('touch forbidden')",
		"q.env.HOME",
		"q.app.package",
		"q.device.serial",
		"q.runAction('echo')",
		"q.fail('bad')",
	}
	for _, effect := range effects {
		t.Run(effect, func(t *testing.T) {
			path := sourceFile(
				t,
				t.TempDir(),
				"recipes.ts",
				"import q from 'quack';try {"+effect+"} catch {} q.recipe({id:'entry',run(){}})",
			)

			_, err := recipe.Load(context.Background(), declarations(path))

			require.Error(t, err)
			assert.Contains(t, err.Error(), "module initialization")
		})
	}
}

func TestDiscoveryCancellationInterruptsModule(t *testing.T) {
	path := sourceFile(t, t.TempDir(), "recipes.ts", `while(true){}`)
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()

	_, err := recipe.Load(ctx, declarations(path))

	require.Error(t, err)
	assert.True(t, errors.Is(err, context.DeadlineExceeded), err)
}

func TestDiscoveryRejectsImportedInvalidEncoding(t *testing.T) {
	dir := t.TempDir()
	sourceFile(t, dir, "helper.ts", string([]byte{0xff}))
	path := sourceFile(t, dir, "recipes.ts", `import './helper'`)

	_, err := recipe.Load(context.Background(), declarations(path))

	require.Error(t, err)
	assert.Contains(t, err.Error(), "UTF-8")
}

func TestDiscoveryReportsImportedSyntaxSource(t *testing.T) {
	dir := t.TempDir()
	broken := sourceFile(t, dir, "helper.ts", `export const broken = ;`)
	path := sourceFile(t, dir, "recipes.ts", `import {broken} from './helper';console.log(broken)`)

	_, err := recipe.Load(context.Background(), declarations(path))

	require.Error(t, err)
	assert.Contains(t, err.Error(), broken+":1:")
}

func TestDiscoveryUnmatchedPatternHasConfigSource(t *testing.T) {
	selected := declarations(filepath.Join(t.TempDir(), "*.ts"))

	_, err := recipe.Load(context.Background(), selected)

	require.Error(t, err)
	assert.Contains(t, err.Error(), selected[0].Source)
}

func TestNoSourcesRequireNoExternalRuntime(t *testing.T) {
	t.Setenv("PATH", t.TempDir())

	program, err := recipe.Load(context.Background(), nil)

	require.NoError(t, err)
	assert.Empty(t, program.Catalog().All())
}

func TestDiscoveryPreservesSourceIdentityForURLCharacters(t *testing.T) {
	for _, directory := range []string{"a b", "a#b", "a?b", "a%b", "Zażółć"} {
		t.Run(directory, func(t *testing.T) {
			path := sourceFile(
				t,
				filepath.Join(t.TempDir(), directory),
				"recipes.ts",
				`import q from 'quack';q.recipe({id:'entry',description:':null',run(){}})`,
			)

			program, err := recipe.Load(context.Background(), declarations(path))

			require.NoError(t, err)
			entries := program.Catalog().All()
			require.Len(t, entries, 1)
			assert.Equal(t, "entry", entries[0].ID().Name())
			assert.Contains(t, entries[0].Source(), path+":1:")
		})
	}
}

func TestDiscoveryRejectsLossyCrossNumericDefaults(t *testing.T) {
	cases := []struct {
		kind  string
		value string
	}{
		{"number", "9007199254740993n"},
		{"bigint", "9007199254740992"},
	}
	for _, tc := range cases {
		t.Run(tc.kind, func(t *testing.T) {
			path := sourceFile(
				t,
				t.TempDir(),
				"recipes.ts",
				`import q from 'quack';q.recipe({id:'entry',params:{id:{type:'`+tc.kind+`',default:`+tc.value+`}},run(){}})`,
			)

			_, err := recipe.Load(context.Background(), declarations(path))

			require.ErrorContains(t, err, "invalid default")
		})
	}
}

func TestRepeatedRegistrationAtSameSourcePositionIsDuplicate(t *testing.T) {
	path := sourceFile(t, t.TempDir(), "recipes.ts", `import q from 'quack';for(let i=0;i<2;i++)q.recipe({id:'entry',run(){}})`)

	_, err := recipe.Load(context.Background(), declarations(path))

	require.ErrorContains(t, err, "declared in both")
}
