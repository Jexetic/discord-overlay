# Discord Voice Overlay

A StreamKit-style voice overlay for OBS that **follows whichever voice channel you're in**. You don't pick a server or channel: join a call and the overlay shows who's there and who's talking.

## How it works

```
Discord app  ⇄  helper (.exe, tray)  ⇄  OBS browser source (http://127.0.0.1:47823/)
                     │
                     └─ sign-in only ─→ Discord API
```

- **helper/** is a small Windows tray app written in Go. It talks to the Discord desktop app over its local IPC pipe, follows your selected voice channel, and serves the overlay page plus a live feed on `127.0.0.1`.
- Sign-in happens in the exe. Each user enters **their own Discord app's** Client ID and Client Secret on the helper's settings page, and they're saved only on that computer (`%APPDATA%\DiscordVoiceOverlay\config.json`). Nothing is baked into the exe, so it's safe to share.

Browser pages can't reach Discord's local IPC pipe, and the browser connection StreamKit uses is limited to old, whitelisted apps. That's why the helper is needed.

## Getting the exe

Download `DiscordVoiceOverlay.exe` from the latest **Build helper** workflow run (Artifacts) or from a release. Pushing a `v*` tag attaches the exe to a release.

## Setup (each user)

1. **Discord app.** In the [Developer Portal](https://discord.com/developers/applications), click **New Application**. On the OAuth2 page, copy the **Client ID**, reset and copy the **Client Secret**, and add the redirect `http://localhost`. Or use app details someone shared with you. In that case the app's owner must add you under **App Testers** and you must accept, because Discord only lets the owner and up to 50 testers use an unapproved app.
2. Run `DiscordVoiceOverlay.exe`. A tray icon appears and the settings page opens.
3. Paste the Client ID and Secret and click **Save and connect**. Discord shows an approval prompt. Click **Authorize**.
4. On the same page, pick colors (including the speaking outline) and options, then copy the URL.
5. In OBS, add a **Browser** source and paste the URL. It's `http://127.0.0.1:47823/` plus any options.
6. If you like, tick **Start with Windows** in the tray menu. **Settings…** in the tray menu reopens the page.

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

## Files and flags

Settings live in `%APPDATA%\DiscordVoiceOverlay\config.json`, next to `token.json` (the saved Discord login) and `helper.log`. The flags `-client-id`, `-client-secret` and `-port` override the file.

## Development

```sh
cd helper
go test ./...
GOOS=windows GOARCH=amd64 go build -ldflags "-H windowsgui" -o DiscordVoiceOverlay.exe .
```
