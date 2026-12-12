# Discord Voice Overlay

A StreamKit-style voice overlay for OBS that **follows whichever voice channel you're in**. You don't pick a server or channel: join a call and the overlay shows who's there and who's talking.

## How it works

```
Discord app  ⇄  helper (.exe, tray)  ⇄  OBS browser source (http://127.0.0.1:47823/)
                     │
                     └─ sign-in only ─→ Discord API
```

- **helper/** is a small Windows tray app written in Go. It talks to the Discord desktop app over its local IPC pipe, follows your selected voice channel, and serves the overlay page plus a live feed on `127.0.0.1`.
- Sign-in happens in the exe: it swaps Discord's one-time code for a token using the app's client secret, which is baked into the exe at build time.

> **About the secret:** anyone with the exe could dig the client secret out of it. For a private app shared with a few friends that's low risk, because Discord only lets the app's testers use RPC. If it ever leaks, reset the secret in the Developer Portal and rebuild.

Browser pages can't reach Discord's local IPC pipe, and the browser connection StreamKit uses is limited to old, whitelisted apps. That's why the helper is needed.

## One-time setup (owner)

1. **Discord app.** In the [Developer Portal](https://discord.com/developers/applications), click **New Application**. Copy the **Client ID**, then reset and copy the **Client Secret** on the OAuth2 page. Add the redirect `http://localhost` under OAuth2 > Redirects.
2. **Testers.** Until Discord approves the app, only you and invited testers can use it (up to 50). Invite friends under **App Testers**, and have each one accept.
3. **Build settings.** In this GitHub repo, open Settings > Secrets and variables > Actions. Add a **variable** `DISCORD_CLIENT_ID` and a **secret** `DISCORD_CLIENT_SECRET`. The **Build helper** workflow then produces `DiscordVoiceOverlay.exe` with both baked in. You'll find it under the workflow run's Artifacts. Pushing a `v*` tag also attaches it to a release.

## Using it (everyone)

1. Run `DiscordVoiceOverlay.exe`. A tray icon appears.
2. The first time, Discord shows an approval prompt. Click **Authorize**.
3. Right-click the tray icon and choose **Customize overlay…** to pick colors and options, then copy the URL.
4. In OBS, add a **Browser** source and paste the URL. It's `http://127.0.0.1:47823/` plus any options.
5. If you like, tick **Start with Windows** in the tray menu.

## Overlay options

Use the setup page, or add these to the URL yourself:

| Option | Example | Default |
|---|---|---|
| `speaking_color` | `speaking_color=ff0000` | `43b581` (StreamKit green) |
| `text_color` | `text_color=ffffff` | white |
| `bg_color`, `bg_opacity` | `bg_color=000000&bg_opacity=0.5` | `1e2124`, `0.95` |
| `text_size`, `avatar_size`, `gap` | `avatar_size=64` | 14, 40, 8 (px) |
| `layout` | `layout=horizontal` | vertical |
| `align` | `align=right` | left |
| `hide_names`, `speaking_only`, `dim_quiet`, `hide_self`, `hide_bots`, `hide_mute_icons` | `speaking_only=true` | off |
| `debug` | `debug=true` | shows connection status |

The markup uses the same class names as StreamKit (`.voice-state`, `.avatar.speaking`, `.name`), so StreamKit custom CSS often works in OBS's Custom CSS box. Each row also has `data-userid` for per-user styling.

## Overrides

Without baked-in values, the helper reads `%APPDATA%\DiscordVoiceOverlay\config.json`:

```json
{ "client_id": "123…", "client_secret": "…", "port": 47823 }
```

You can also pass `-client-id`, `-client-secret` and `-port` flags. The log is `helper.log` in the same folder.

## Development

```sh
cd helper
go test ./...
GOOS=windows GOARCH=amd64 go build -ldflags "-H windowsgui" -o DiscordVoiceOverlay.exe .
```
