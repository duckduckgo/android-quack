package main

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestCLIProcessContracts(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)
	binary := filepath.Join(root, "quack")
	build := exec.Command("go", "build", "-ldflags", "-X main.Version=m10-test", "-o", binary, ".")
	buildOutput, err := build.CombinedOutput()
	require.NoError(t, err, string(buildOutput))
	env := []string{
		"PATH=" + root,
		"HOME=" + root,
		"XDG_CONFIG_HOME=" + filepath.Join(root, "personal"),
	}
	usage := strings.Replace(mustCommandHelp(t, ""), "quack "+Version, "quack m10-test", 1)
	cases := []struct {
		name   string
		args   []string
		status int
		stdout string
		stderr string
	}{
		{
			"nonterminal startup",
			nil,
			0,
			usage,
			"",
		},
		{
			"explicit ui requires terminal",
			[]string{"ui"},
			2,
			"",
			"error[usage]: ui requires terminal input and output\n",
		},
		{
			"ui help outside terminal",
			[]string{"ui", "--help"},
			0,
			mustCommandHelp(t, "ui"),
			"",
		},
		{
			"root options require command first",
			[]string{"--output", "json", "ui"},
			2,
			"",
			"error[usage]: put options after a command; use quack ui for TUI options\n",
		},
		{
			"general help command",
			[]string{"help"},
			0,
			usage,
			"",
		},
		{
			"short help flag",
			[]string{"-h"},
			0,
			usage,
			"",
		},
		{
			"help flag",
			[]string{
				"--help",
			},
			0,
			usage,
			"",
		},
		{
			"command help",
			[]string{
				"run",
				"--help",
			},
			0,
			mustCommandHelp(t, "run"),
			"",
		},
		{
			"selected command help",
			[]string{
				"list",
				"--device",
				"phone",
				"--help",
			},
			0,
			mustCommandHelp(t, "list"),
			"",
		},
		{
			"initialization help",
			[]string{
				"init",
				"--user",
				"--help",
			},
			0,
			mustCommandHelp(t, "init"),
			"",
		},
		{
			"help command",
			[]string{"help", "run"},
			0,
			mustCommandHelp(t, "run"),
			"",
		},
		{
			"removed version flag",
			[]string{
				"--version",
			},
			2,
			"",
			"error[usage]: put options after a command; use quack ui for TUI options\n",
		},
		{
			"version command",
			[]string{
				"version",
			},
			0,
			"quack m10-test\n",
			"",
		},
		{
			"json version",
			[]string{
				"version",
				"--output",
				"json",
			},
			0,
			"{\"type\":\"version\",\"text\":\"quack m10-test\\n\"}\n",
			"",
		},
		{
			"invalid implicit output",
			[]string{
				"--output",
				"unknown",
			},
			2,
			"",
			"error[usage]: put options after a command; use quack ui for TUI options\n",
		},
		{
			"removed open command",
			[]string{
				"open",
			},
			2,
			"",
			"error[usage]: unknown command; use quack --help\n",
		},
		{
			"removed actions command",
			[]string{
				"actions",
			},
			2,
			"",
			"error[usage]: unknown command; use quack --help\n",
		},
		{
			"removed json flag",
			[]string{
				"--json",
				"version",
			},
			2,
			"",
			"error[usage]: put options after a command; use quack ui for TUI options\n",
		},
		{
			"removed jsonl value",
			[]string{
				"version",
				"--output",
				"jsonl",
			},
			2,
			"",
			"error[usage]: --output must be human or json\n",
		},
		{
			"unknown command",
			[]string{"unknown", "--output", "json"},
			2,
			"",
			"{\"type\":\"diagnostic\",\"level\":\"error\",\"code\":\"usage\",\"message\":\"unknown command; use quack --help\"}\n",
		},
		{
			"unknown option before json output",
			[]string{"run", "x", "--bogus", "--output", "json"},
			2,
			"",
			"{\"type\":\"diagnostic\",\"level\":\"error\",\"code\":\"usage\",\"message\":\"invalid command options; use quack --help\"}\n",
		},
		{
			"invalid option value before json output",
			[]string{"run", "x", "--timeout", "soon", "--output", "json"},
			2,
			"",
			"{\"type\":\"diagnostic\",\"level\":\"error\",\"code\":\"usage\",\"message\":\"--timeout must be a duration of 0 or more\"}\n",
		},
		{
			"duplicate argument",
			[]string{
				"run",
				"inspect",
				"token=secret",
				"token=other",
				"--output",
				"json",
			},
			2,
			"",
			"{\"type\":\"diagnostic\",\"level\":\"error\",\"code\":\"duplicate_argument\",\"message\":\"supply \\\"token\\\" only once\",\"problems\":[{\"code\":\"duplicate_argument\",\"parameter\":\"token\",\"field\":\"argument\"}]}\n",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cmd := exec.Command(binary, tc.args...)
			cmd.Dir = root
			cmd.Env = env
			var stdout, stderr bytes.Buffer
			cmd.Stdout, cmd.Stderr = &stdout, &stderr

			err := cmd.Run()

			if tc.status == 0 {
				assert.NoError(t, err)
			} else {
				var exit *exec.ExitError
				require.ErrorAs(t, err, &exit)
				assert.Equal(t, tc.status, exit.ExitCode())
			}
			assert.Equal(t, tc.stdout, stdout.String())
			assert.Equal(t, tc.stderr, stderr.String())
		})
	}
	t.Run("initialization preserves bytes", func(t *testing.T) {
		cmd := exec.Command(binary, "init")
		cmd.Dir, cmd.Env = root, env
		path := filepath.Join(root, ".quack", "config.toml")

		output, err := cmd.CombinedOutput()

		require.NoError(t, err, string(output))
		assert.Equal(
			t,
			"Created "+path+"\nCreated "+filepath.Join(
				root,
				".quack",
				"recipes.ts",
			)+"\nCreated "+filepath.Join(
				root,
				".quack",
				"quack.d.ts",
			)+"\n",
			string(output),
		)
		files, err := os.ReadDir(filepath.Dir(path))
		require.NoError(t, err)
		require.Len(t, files, 3)
		assert.Equal(t, "config.toml", files[0].Name())
		original := []byte("# user data\n[[recipes]]\napp='.*'\nfiles=['recipes.ts']\n")
		require.NoError(t, os.WriteFile(path, original, 0600))
		repeat := exec.Command(binary, "init", "--output", "json")
		repeat.Dir, repeat.Env = root, env

		output, err = repeat.CombinedOutput()

		require.NoError(t, err, string(output))
		var got struct {
			Type  string                     `json:"type"`
			Files []initializationFileOutput `json:"files"`
		}
		require.NoError(t, json.Unmarshal(output, &got))
		assert.Equal(t, "initialization", got.Type)
		assert.Equal(t, []initializationFileOutput{
			{
				Path: path,
			},
			{
				Path: filepath.Join(root, ".quack", "recipes.ts"),
			},
			{
				Path: filepath.Join(root, ".quack", "quack.d.ts"),
			},
		}, got.Files)
		data, err := os.ReadFile(path)
		require.NoError(t, err)
		assert.Equal(t, original, data)
	})
}
