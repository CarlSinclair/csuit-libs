# Android shell

A native Android front end for a server rendered web application, shared by every app that needs one. There is no web view: the server sends each page as typed JSON and the shell draws it with Android views. The app supplies its name, address, colours, icons and the few parts only it has.

## How a page gets to the phone

- The app asks for the same addresses as a browser, with `Accept: application/vnd.app-page+json`. The `appui` package of this library sits in front of the handlers as middleware, reads the HTML they render and answers with a `Page`: title, navigation, nodes, sheets. Handlers, permissions and translations are the same for web and app.
- What a script does on the web is said again in the product's `appui.RuleSet`: `Buttons` and `Nodes` by selector, `Forms`, `Answers` for JSON endpoints that should open as a sheet, `Prepare` and `Finish` for the whole page. Controls no rule explains are counted in `Page.Unhandled`; a test in each product keeps that at zero.
- Selectors know tag, `#id`, `.class`, `[attr]`, `[attr=value]` and commas, not descendants.
- Redirects arrive as 200 with `{"go": path}` or `{"outside": url}`. Forms are posted with `X-UI-Swap`, `X-UI-Return`, `X-CSRF-Token`, `X-App-Session: 1` and `Origin`. 401 with `X-Session-Ended: 1` means sign in again.
- The session is the ordinary login cookie.

## What the shell does

- `PageHost` loads pages, keeps the way back, runs actions, sheets and confirmations. `Surface` draws the nodes and holds the fields of the forms. `Look` has the colours and basic views.
- Asks once for the account's address, or for a full domain (`fullDomain`), or for nothing (`fixedHost`). `linkHosts` names more hosts whose links the app opens; the manifest of the app needs the matching intent filter and the host an `assetlinks.json`.
- Addresses of other hosts open in the phone's browser or the matching app. Payment, bank and sign-in pages of other companies are among them.
- Fields for files, dates, colours, money, look-ups, repeats, passkeys. A split phone field of `phonekit` becomes one field that takes the full international number.
- Offline screen for connection failures and 502, 503, 504 and 52x answers, which tries again when the network returns.
- Push without a distributor app: with Google services and an `FcmConfig` through FCM (the server needs `FCM_SERVICE_ACCOUNT_FILE`), else through the product's gateway (`pushgw`, mounted at `<push prefix>/gw/`). Messages are encrypted for the device either way. The gateway uses one long poll in a foreground service that the settings of the app switch. A UnifiedPush distributor chosen on the phone is used if there is one.
- Optional media detection (`mediaScrobble`) through notification access, for the apps in `scrobbleServices`. An app that does not want it removes the listener service from its manifest with `tools:node="remove"`.
- Sign-in to a video history service happens in a web view of that service, because only its own page can do it. It is the single web view left.

## Using it in an app

1. Include the module in `settings.gradle.kts`, and `:codes` beside it if the app scans or shows codes:

   ```kotlin
   include(":shell")
   project(":shell").projectDir = file("../../lib/android/shell")
   ```

2. Install the configuration in `Application.onCreate`:

   ```kotlin
   Shell.install(this, ShellConfig(
       appName = getString(R.string.app_name),
       hostPrefix = "https://",
       hostSuffix = ".example.org",
       pushChannelName = getString(R.string.push_channel),
       bottomNavPaths = listOf("/dashboard"),
       nodes = mapOf("chart" to ::chartView),
   ))
   ```

3. Parts of its own: `nodes` draws a node type the server names (`(PartScope, JSONObject) -> View`), `natives` runs a named action, `pages` replaces a whole page. `PartScope` gives the host, the look, `bind` to send values with the form, `watch`, `refused` and `run`.
4. Override `shell_accent`, `shell_background`, `shell_splash_icon`, `shell_notification_icon` in the app. Menu icons are drawables named `shell_icon_fa_<name>`; add those the shell lacks to the app.

## Building

JDK 17, Gradle 8.10 and the Android SDK 35: `gradle -PshellDir=<path to this shell> assembleRelease` in the app's `android` directory. Without the `ANDROID_KEYSTORE_*` variables the build is signed with the debug key and cannot update an installed release.
