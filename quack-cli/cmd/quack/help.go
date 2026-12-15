package main

const rootHelp = ` - Run debug actions in your Android app from your computer

Usage:
  quack                       Open the terminal UI
  quack COMMAND [options]

Commands:
  ui          Open the terminal UI
  devices     List devices and apps with Quack
  list        List actions and recipes
  run         Run an action or recipe
  init        Create configuration and a starter recipe
  version     Show the version
  help        Show help for a command

Options:
  -h, --help  Show this help

Commands have their own options, such as --device, --app and --output.
See them with quack help run or quack run --help.

Examples:
  quack devices
  quack list --app com.example.debug
  quack run app.greet name=Duck --device emulator-5554
`

var help = map[string]string{
	"ui": `Usage: quack ui [options]

Open the terminal UI to pick a device and app and browse actions and recipes.

Options:
  --device SERIAL      Device to use; overrides ANDROID_SERIAL
  --app PACKAGE        App to use
  --project ROOT       Project root containing .quack/config.toml
  --timeout DURATION   Limit discovery and preparation (default 10s, 0 for none)
  --output human|json  json starts with structured data visible; /data toggles it
  -h, --help           Show this help

Notes:
  Plain quack opens the UI only in a terminal. It shows help instead when
  AI_AGENT is set, or CI is set to anything other than empty, false or 0.
  quack ui ignores AI_AGENT and CI but still needs a terminal.
`,
	"devices": `Usage: quack devices [options]

List devices and the apps on them that include Quack.

Options:
  --timeout DURATION   Limit discovery (default 10s, 0 for none)
  --output human|json  Output format; json prints one record per line
  -h, --help           Show this help
`,
	"list": `Usage: quack list [FILTER] [options]

List the actions and recipes the selected app offers.

Arguments:
  FILTER                Text to match in a name or description, ignoring case

Options:
  --device SERIAL       Device to use; overrides ANDROID_SERIAL
  --app PACKAGE         App to use
  --project ROOT        Project root containing .quack/config.toml
  --kind action|recipe  Show only actions or only recipes
  --timeout DURATION    Limit discovery and preparation (default 10s, 0 for none)
  --output human|json   Output format; json prints one record per line
  -h, --help            Show this help

Examples:
  quack list
  quack list greet
  quack list --kind recipe
`,
	"run": `Usage: quack run NAME [name=value ...] [options]

Run an action or recipe on the selected app. Recipes run their steps in order.

Arguments:
  NAME                    Action or recipe name, as shown by quack list
  name=value              Parameter value; repeat for more parameters

Options:
  --device SERIAL         Device to use; overrides ANDROID_SERIAL
  --app PACKAGE           App to use
  --project ROOT          Project root containing .quack/config.toml
  --kind action|recipe    Match only an action or only a recipe
  --timeout DURATION      Limit discovery and preparation (default 10s, 0 for none)
  --run-timeout DURATION  Limit the run itself (default 5m, 0 for none)
  --output human|json     Output format; json prints one record per line
  -h, --help              Show this help

Examples:
  quack run app.greet name=Duck
  quack run app.greet title=                    Empty string
  quack run app.tag tags='[]'                   Empty list
  quack run app.tag tags='["eu","us"]'          List with two elements
  quack run smoke --kind recipe --run-timeout 0
`,
	"init": `Usage: quack init [options]

Create Quack configuration, a starter recipe and editor types.
Existing recipes are kept; quack.d.ts is refreshed.

Options:
  --project ROOT       Create .quack/config.toml in ROOT (default: current directory)
  --user               Create personal configuration in
                       $XDG_CONFIG_HOME/quack/config.toml or ~/.config/quack/config.toml
  --output human|json  Output format; json prints one record per line
  -h, --help           Show this help

Examples:
  quack init
  quack init --user

Notes:
  --user cannot be combined with --project.
`,
	"version": `Usage: quack version [options]

Show the version.

Options:
  --output human|json  Output format; json prints one record per line
  -h, --help           Show this help
`,
	"help": `Usage: quack help [COMMAND]

Show general help, or help for COMMAND.
`,
}

// commandHelp returns the help for a command, or the root help for "". It
// reports false for an unknown command.
func commandHelp(name string) (string, bool) {
	if name == "" {
		return "quack " + Version + rootHelp, true
	}
	text, ok := help[name]
	return text, ok
}
