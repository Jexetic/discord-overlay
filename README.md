# Discord Voice Overlay

A StreamKit-style voice overlay for OBS that **follows whichever voice channel you're in**. You don't pick a server or channel: join a call and the overlay shows who's there and who's talking.

## How it works

```
Discord app  ⇄  helper (.exe, tray)  ⇄  OBS browser source (http://127.0.0.1:47823/)
                     │
                     └─ sign-in only ─→ Cloudflare Worker (holds the client secret) → Discord API
```

- **helper/** is a small Windows tray app written in Go. It talks to the Discord desktop app over its local IPC pipe, follows your selected voice channel, and serves the overlay page plus a live feed on `127.0.0.1`.
- **worker/** is a Cloudflare Worker that swaps Discord's one-time sign-in code for a token. It holds the app's client secret, so you can share the helper without sharing the secret.

Browser pages can't reach Discord's local IPC pipe, and the browser connection StreamKit uses is limited to old, whitelisted apps. That's why the helper is needed.

## One-time setup (owner)

1. **Discord app.** In the [Developer Portal](https://discord.com/developers/applications), click **New Application**. Copy the **Client ID**, then reset and copy the **Client Secret** on the OAuth2 page. Add the redirect `http://localhost` under OAuth2 > Redirects.
2. **Testers.** Until Discord approves the app, only you and invited testers can use it (up to 50). Invite friends under **App Testers**, and have each one accept.
3. **Worker.**
   ```sh
   cd worker
   npm install
   # put your Client ID in wrangler.toml (DISCORD_CLIENT_ID)
   npx wrangler login
   npx wrangler secret put DISCORD_CLIENT_SECRET
   npx wrangler deploy
   ```
   Note the `https://….workers.dev` URL it prints.
4. **Build settings.** In this GitHub repo, open Settings > Secrets and variables > Actions > **Variables**. Add `DISCORD_CLIENT_ID` and `TOKEN_URL` (the Worker URL). The **Build helper** workflow then produces `DiscordVoiceOverlay.exe` with both baked in. Pushing a `v*` tag also attaches the exe to a release.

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
{ "client_id": "123…", "token_url": "https://….workers.dev", "port": 47823 }
```

You can also pass `-client-id`, `-token-url` and `-port` flags. The log is `helper.log` in the same folder.

## Development

```sh
cd helper
go test ./...
GOOS=windows GOARCH=amd64 go build -ldflags "-H windowsgui" -o DiscordVoiceOverlay.exe .
```
