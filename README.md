# Quack

Run debug actions in your Android app from your computer.

```sh
$ quack run app.greet name=Duck
Hello, Duck!
```

You write the actions in Kotlin, where they can use your app's existing code. Quack lets you run them from a terminal. When you need several steps, you can put them together in a recipe.

## Android

An action is a piece of app code you want to call while developing. It could sign in a test account, clear a database, or open a particular screen. Let's start with one that greets someone by name.

### Install

Add Quack to your app's debug dependencies:

```kotlin
dependencies {
  debugImplementation("com.duckduckgo:android-quack:0.1.1")
}
```

### Your first action

Implement `QuackAction` and give it an ID. This is the name you'll use to run it from your computer:

```kotlin
class GreetAction : QuackAction {
  override val id = "app.greet"
  override val description = "Say hello"

  private val name = Param.string("name", "Who to greet").required()
  override val params = listOf(name)

  override suspend fun run(args: Args, output: Output): Outcome {
    output.log("Preparing greeting")
    return Outcome.Ok("Hello, ${args[name]}!")
  }
}
```

Here, `name` is a required string parameter. Quack asks for it in the terminal UI, or you can pass it on the command line as `name=Duck`. Inside the action, `args[name]` gives you the typed value.

Action IDs contain ASCII letters, digits, `_`, `.`, and `-`. They must be nonempty
and cannot start with `-`.

`output.log()` sends a message while the action runs. Returning `Outcome.Ok` finishes it with a success message. If the action can't do what was requested, return `Outcome.Error("Reason")` instead.

Next, register the action with a server and start it from your application's `onCreate()`:

```kotlin
class DebugApplication : Application() {
  override fun onCreate() {
    super.onCreate()
    QuackServer.Builder(this)
      .action(GreetAction())
      .build()
      .start()
  }
}
```

Once you've installed the app, the CLI can find its actions. The server logs and omits invalid action declarations by default. Call `.throwOnMisconfiguration()` on the builder to make `build()` reject them instead.

Actions run on `Dispatchers.IO` by default. Use `.actionDispatcher(dispatcher)` when app code needs another dispatcher. Calls can overlap on the same action instance, so actions must coordinate access to shared state.

### Parameters

Parameters are optional unless you make them required. An omitted optional value is `null`. Required parameters need a value, but an empty string or empty list counts as present. Keep the final parameter instance returned by modifiers in `params` and use that instance with `args[param]`.

In the greeting example, we could give `name` a default instead:

```kotlin
Param
  .string("name", "Who to greet")
  .withDefault("Duck")
```

Now the action can run without a `name` argument. Passing one still overrides the default. You can suggest values with `.hints(listOf("Duck", "Goose"))`. The terminal UI offers these as you type, but you're free to enter something else. Parameters also support numbers, booleans, string lists, and enums.

Enum values match without regard to case. Pass string lists as JSON arrays, such as `tags='["duck","goose"]'` or `tags='[]'`. The shell removes the single quotes.

For values you keep in your computer's environment, bind the parameter to a variable:

```kotlin
Param
  .string("token")
  .env("QUACK_TOKEN")
  .required()
```

When you leave `token` out, Quack reads `QUACK_TOKEN` on your computer and sends its value to the app. An explicit argument takes precedence. A nonempty environment value also takes precedence over a declared default. An unset or empty environment variable uses the default or the parameter's absence policy. Environment bindings are resolved on the host; direct in-app calls do not read them.

## CLI

Run `quack` to browse your app's actions, fill in their parameters, and see the results. You can also call actions directly from your shell, which is useful when you already know what you want to run or are writing a script.

### Install

Install the CLI with:

```sh
brew tap duckduckgo/android-quack https://github.com/duckduckgo/android-quack.git
brew install duckduckgo/android-quack/quack
```

You'll need `adb` on your `PATH` and a connected device or emulator with debugging enabled. Use matching versions of the Android library and CLI.

### Run an action

With the app installed, you can list its actions and run the greeting:

```sh
quack list
quack run app.greet name=Duck
```

Quack starts the app in the background if it isn't running. If you have more than one device or app available, choose the target explicitly:

```sh
quack run --device emulator-5554 --app com.example.debug app.greet name=Duck
```

You can leave out `--device` and `--app` when there's only one target. Quack also reads `ANDROID_SERIAL`, so it can use the device you've selected for other ADB commands.

`quack run` stops a run after 5 minutes. Use `--run-timeout 30m` for a longer limit or `--run-timeout 0` for none. `--timeout` limits finding the target and preparing the run, 10 seconds by default, and `0` also removes it.

Use these commands to browse and run actions and recipes:

| Command                         | What it does                                                        |
| ------------------------------- | ------------------------------------------------------------------- |
| `quack`                         | Open the terminal UI, or show help outside a terminal or when agent/CI settings suppress it. |
| `quack help [command]`         | Show general help or help for a command.                             |
| `quack list [query]`            | List actions and recipes, optionally filtering names or descriptions.           |
| `quack run <id> [key=value]...` | Run an action or recipe.                                            |

### Recipes

Recipes combine app actions and host or device operations in a TypeScript file. Quack bundles local imports and runs recipes in its embedded JavaScript runtime. Initialize recipes config in your project:

```sh
quack init
```

This creates missing `.quack/config.toml` and `.quack/recipes.ts` files and writes `.quack/quack.d.ts`. Run `quack init` again after upgrading quack to refresh `quack.d.ts`. It keeps your edits to the other two files. If `config.toml` already has `[[recipes]]` entries, init leaves it unchanged and creates `recipes.ts` only when an entry lists it.

```typescript
/// <reference path="./quack.d.ts" />
import quack from 'quack';

quack.recipe({
  id: 'setup.greet',
  description: 'Open the app and greet a user',
  params: {name: {type: 'string', default: 'Duck'}},
  run(args) {
    quack.app.open();
    const result = quack.runAction('app.greet', {name: args.name});
    quack.log(result.message, result.data);
  },
});
```

Run it like an action:

```sh
quack run setup.greet name=Goose
```

Recipes can run app actions, open the app, run commands on your computer or device, and pause between steps. Use TypeScript loops and conditions to combine steps, and share code between recipe files. Steps run in order, and a failure stops the recipe unless you handle it. Messages from actions and recipes appear as they run. See [quack.d.ts](quack-cli/internal/recipe/typescript/quack.d.ts) for the full recipe API documentation.

`quack run` shows each step on stderr as it starts and finishes, including a failure that the recipe catches. Logs from an action are indented under its step, and a failed command shows its stderr:

```text
→ app: open
✓ app: open · 820ms
→ action: app.greet name=Goose
    greeting Goose
✓ action: app.greet name=Goose · Hello, Goose! · 1.2s
→ shell: pm clear com.example.debug
✗ shell: pm clear com.example.debug · exit 1 · 340ms
    Error: java.lang.SecurityException
```

A canceled step ends with `⊘` and `canceled`. When a step's failure ends the recipe, its line is repeated at the end of stderr, after the other steps. The outcome line on stdout follows: the message, or `done`, with any data beneath. A failed run shows its status, message and code, such as `error: no account · denied`, or only `failed` when the repeated step line already gives the reason. When Quack sent the request and got no answer, the line ends with `the app may have run the action`. On a terminal, finished steps are green, failed and canceled steps are yellow, and the repeated line is red. The outcome line on stdout is green when the run succeeds, yellow when it is canceled, and red when it fails. Logs and command output stay uncolored. Set `NO_COLOR` to turn color off. Step labels, messages, data, command output and a failed recipe's outcome hide values that come from environment variables as `***`. Values shorter than six characters and booleans stay visible. In the interactive TUI, each step is one line with a spinner that becomes the finished line when the step ends. Finished steps are green. A failure that the recipe catches and a canceled step are yellow. The failure that ends the recipe is red, and the run line then reads `failed`. The run line reads like the outcome line, followed by the duration. The run line is green when the run succeeds, yellow when it is canceled, and red when it fails. With `--output json`, each step writes a `step` event when it starts and another when it finishes:

```json
{"type":"step","state":"started","id":2,"kind":"action","label":"app.greet name=Goose"}
{"type":"step","state":"finished","id":2,"status":"ok","duration_ms":1240,"message":"Hello, Goose!"}
```

The `kind` is `action`, `wait`, `app`, `shell`, or `host`. The `status` is `ok`, `failed`, or `canceled`. A finished step can also have `code`, `data` for an action's result, and `command` with the exit code and output of a failed command. When a step's failure ends the recipe, the `outcome` event names the step in `step`.

Recipe parameters support strings, numbers, large integers, booleans, string lists, and enums (`string`, `number`, `bigint`, `boolean`, `string_list`, and `enum`). You can make parameters required, give them defaults, suggest values, or read them from environment variables, just as with actions.

If an action and a recipe have the same ID, use `--kind action` or `--kind recipe` to choose between them.

### Where recipes live

Project recipes live in `.quack/`. Quack finds them when you run it from anywhere inside the project. Use `--project <root>` to select a project from elsewhere.

The generated `.quack/config.toml` loads `recipes.ts` for all apps. To keep recipes for a particular app, set its package pattern:

```toml
[[recipes]]
app = "com[.]example[.]debug"
files = ["recipes.ts"]
```

You can add more recipe files or share them between app variants. File paths are relative to the config file, and the `app` pattern matches the app's whole package name.

### Personal recipes and project mappings

Run `quack init --user` to create personal recipes outside the project. These live in `~/.config/quack`, or `$XDG_CONFIG_HOME/quack` when set. Quack loads personal and project recipes together.

You can also map an app to a project in your personal `config.toml`, so Quack finds its recipes when you're outside the project:

```toml
[[projects]]
app = "com[.]example[.]debug"
path = "~/projects/my-app"
```

The path points to the project containing `.quack/`. An explicit `--project` or the project you're working in takes precedence over this mapping.

### Troubleshooting

When Quack can't find a target, `quack run` and `quack list` name the problem and list each device with its fix. With `--output json`, the error's `code` tells you which case it is. With several devices, Quack reports the most common problem. If `--app` rules out a device that has Quack apps, Quack reports `no_target` instead, because a typo in the filter is the likelier mistake. `quack devices` reports `adb_missing` and `adb_failed` the same way. In the interactive session, the device picker shows the same fixes and keeps checking. The picker shown at startup connects on its own once a single target is usable. After `/device` or `/app`, you choose the target yourself.

| `code` | Fix |
| --- | --- |
| `adb_missing` | Install Android SDK platform-tools and put `adb` on your `PATH`. |
| `adb_failed` | Check the adb error, then try `adb kill-server`. |
| `no_devices` | Start an emulator or connect a phone with USB debugging on. |
| `device_unauthorized` | Accept the USB debugging prompt on the device. |
| `device_offline` | Reconnect it, or restart adb with `adb kill-server`. |
| `device_query_failed` | When adb answered with an error, the device line shows it. When the device is in another adb state, such as `recovery` or `no permissions`, wait for it to boot into Android, or check its USB connection and permissions. |
| `no_app` | Install a debug build that includes `com.duckduckgo:android-quack`. |
| `no_target` | Check `--device`, `--app`, and `ANDROID_SERIAL` against the devices listed. |
| `ambiguous_target` | Pick one with `--device` and `--app`. |

## Releasing

Releases need the [`gh stack`](https://github.com/github/gh-stack) extension. Add your changes to the `[Unreleased]` section of `CHANGELOG.md` before you start.

1. From an up-to-date, clean `trunk`, run `.scripts/prepare_release.sh` and choose the version bump. It opens a stack of two pull requests: one sets the release version and dates the changelog, the other sets the next snapshot version.
2. Merge the stack.
3. Run `.scripts/tag_release.sh` and push the tag with the command it prints.

Pushing the tag starts the release workflow. It publishes the library to Maven Central, creates the GitHub release with the CLI archive, and updates the Homebrew formula.

## License

Copyright 2026 DuckDuckGo. Licensed under the [Apache License, Version 2.0](LICENSE.md).
