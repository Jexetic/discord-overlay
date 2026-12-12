// Token exchange for the Discord Voice Overlay helper.
//
// The helper gets a one-time `code` from the Discord desktop client (RPC AUTHORIZE)
// and sends it here. This Worker adds the app's client secret, which never leaves
// Cloudflare, and returns Discord's token response unchanged.
//
// POST /token  { "code": "..." }            -> exchange an authorization code
// POST /token  { "refresh_token": "..." }   -> refresh an access token

const DISCORD_TOKEN_URL = "https://discord.com/api/oauth2/token";

export default {
  async fetch(request, env) {
    const url = new URL(request.url);
    if (url.pathname === "/" && request.method === "GET") {
      return new Response("Discord Voice Overlay token service is running.\n");
    }
    if (url.pathname !== "/token" || request.method !== "POST") {
      return json({ error: "not_found" }, 404);
    }
    if (!env.DISCORD_CLIENT_ID || !env.DISCORD_CLIENT_SECRET) {
      return json({ error: "server_not_configured" }, 500);
    }

    let body;
    try {
      body = await request.json();
    } catch {
      return json({ error: "invalid_json" }, 400);
    }

    const base = {
      client_id: env.DISCORD_CLIENT_ID,
      client_secret: env.DISCORD_CLIENT_SECRET,
    };

    if (typeof body?.code === "string" && body.code) {
      // RPC codes are usually exchanged without a redirect_uri. If Discord
      // insists on one, retry with the configured REDIRECT_URI.
      let res = await exchange({ ...base, grant_type: "authorization_code", code: body.code });
      if (!res.ok && env.REDIRECT_URI) {
        const text = await res.clone().text();
        if (/redirect/i.test(text)) {
          res = await exchange({
            ...base,
            grant_type: "authorization_code",
            code: body.code,
            redirect_uri: env.REDIRECT_URI,
          });
        }
      }
      return passthrough(res);
    }

    if (typeof body?.refresh_token === "string" && body.refresh_token) {
      return passthrough(
        await exchange({ ...base, grant_type: "refresh_token", refresh_token: body.refresh_token })
      );
    }

    return json({ error: "missing_code_or_refresh_token" }, 400);
  },
};

function exchange(params) {
  return fetch(DISCORD_TOKEN_URL, {
    method: "POST",
    headers: { "Content-Type": "application/x-www-form-urlencoded" },
    body: new URLSearchParams(params),
  });
}

async function passthrough(res) {
  return new Response(await res.text(), {
    status: res.status,
    headers: { "Content-Type": "application/json" },
  });
}

function json(obj, status = 200) {
  return new Response(JSON.stringify(obj), {
    status,
    headers: { "Content-Type": "application/json" },
  });
}
