# Buzz Lab

Records vibration in a car with a phone, and shows whether it stays at one frequency or climbs with wheel speed.

> **This was fully vibe coded.** An AI wrote the code, guided by one person. It's a personal project to help analyse my own car. It hasn't been professionally reviewed, it comes with no support or warranty, and its results aren't a diagnosis. Don't use it for safety decisions, and don't use your phone while driving.

| Record | Compare |
|---|---|
| <img src="docs/home.png" width="300" alt="Home screen with car, phone position and Start recording"> | <img src="docs/analysis.png" width="300" alt="Analysis screen comparing two cars, with strength by speed and frequency"> |

A shared results page:

<img src="docs/share.png" width="640" alt="Web page comparing two cars' vibration by frequency and by speed">

The cars and drives in these screenshots are made up.

- `app/`: Android app in Kotlin, no Gradle. One file per screen, with shared building blocks in `Ui.kt`. Records the accelerometer at full rate with GPS speed, draws strength by speed and frequency, averages drives per car, exports, and syncs. A Feel tab plays calibrated pulses through the phone's haptic audio channel.
- `server/`: one Go binary with SQLite and basic auth. Its API guide is `server/llms.txt`.
- `tools/`: Python analysis (numpy, scipy) for the CSV layout the app and phyphox export.

## App
`app/build.sh <tools>` needs a folder holding a JDK in `jdk/`, the Kotlin compiler in `kotlinc/`, an Android platform and build-tools, and [ktlint](https://github.com/pinterest/ktlint) as `ktlint`. The build formats the Kotlin to the official Kotlin coding conventions (set in `app/.editorconfig`) and stops on anything it can't fix. `LINT=check` only checks, which is what runs before anything is published here. `app/test.sh <tools>` runs the tests: JUnit 5 on the JVM, on synthetic drives, so no real data is needed. They check that a known buzz comes out at the right frequency, speed and strength, that trips add up, that exports leave positions and number plates out unless asked, and that an export imports back as the same drive. The tools folder also needs `test/` holding `junit-platform-console-standalone-*.jar` and `json-*.jar` (org.json). `app/smoke.sh <adb>` installs the build on a connected phone, opens every tab and fails on a crash; it won't run while a drive is recording. R8 shrinks the Kotlin library into the app. It makes a signing key in `app/.keys` the first time. Keep that key: without it, updates mean uninstalling the app, which deletes its drives. The build is debuggable and has developer hooks, so treat it as a personal build.

## Server
Set `BUZZ_USER` and `BUZZ_PASS` (16 characters or more), and optionally `BUZZ_DATA`, `BUZZ_ADDR` and `BUZZ_APK`. Put it behind HTTPS: the app refuses plain http. Uploads can include positions, so keep it private.

    cd server && go test ./... && go build -o buzz-backend .

## Share links
The app can make a read-only web page of chosen drives, with an expiry and an optional PIN. Links are random keys, stored only as hashes. They never show positions, plates, notes or raw readings.

## Web dashboard and sign-in
With GOOGLE_CLIENT_ID, GOOGLE_CLIENT_SECRET, BUZZ_PUBLIC_URL and BUZZ_GOOGLE_EMAILS set, the server shows a dashboard at / to allowed Google accounts. The app can sign in the same way through the phone's browser (PKCE, one key per phone, signed out from Settings), or skip and stay offline. Basic auth still works for scripts.

## Reading results
A phone resting loosely can add its own resonance. Compare drives only on the same road, phone position and speed. The numbers do not show a cause.

## Licence
Buzz Lab is source-available under the [PolyForm Noncommercial License 1.0.0](LICENSE.md). You may read, run, change and share it for personal, hobby, research, educational or charitable use.

Any commercial use needs a separate commercial licence. That includes selling it, putting it in a paid product or service, or using it inside a business. To ask for one, open an issue or contact [@thomasmillercf](https://github.com/thomasmillercf).
