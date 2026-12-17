# Next.js integration

`APP_URL` is the API origin; `FRONTEND_URL` is the Next.js origin. The backend serves data, binary
images, RSS and operational endpoints. Next.js owns page routing, forms, navigation, metadata,
privacy/rules pages and rendering. The API contract is [../api/openapi.yaml](../api/openapi.yaml).

## Sign in and sessions

1. Generate 32 random bytes, encode with unpadded base64url as the verifier, and compute
   `base64url(SHA256(verifier))` as the challenge. Keep the verifier in the initiating browser's
   session storage, or in a server-side Next.js session.
2. Navigate (do not fetch) to `{APP_URL}/auth/github?code_challenge=<challenge>` or `/auth/google`.
   The API uses short-lived HttpOnly, SameSite=Lax cookies for OAuth state only. HTTPS sets Secure.
3. The provider calls `{APP_URL}/auth/{provider}/callback`. The API verifies state and redirects
   to `{FRONTEND_URL}/auth/callback?code=<handoff>`. Cancellation/failure instead returns
   `?error=cancelled` or `?error=failed`; invalid state returns JSON 400 on the API origin.
4. Exchange the code within two minutes:

   ```http
   POST /api/v1/auth/token
   Content-Type: application/json

   {"code":"<handoff>","code_verifier":"<original verifier>"}
   ```

   The response has `token`, `expires_at`, `onboarded`, `provider` and optional `suggested_name`.
   Remove the callback code from browser history and clear the verifier after exchange.
5. Send `Authorization: Bearer <token>` on authenticated calls. If `onboarded` is false, show the
   profile form and call `POST /api/v1/me`. Existing identities and verified-email linking are
   preserved. Use `GET /api/v1/handles/{handle}` and `/api/v1/colors` for onboarding helpers.
6. Refresh an unexpired token with `POST /api/v1/auth/refresh`; tokens last 30 days. Sign out by
   discarding the token. There is no server-side revocation endpoint. Handoff codes are stateless
   and can be exchanged again with the correct verifier until their two-minute expiry.

For a Next.js server session, keep the API token server-side and use an HttpOnly frontend cookie.
Protect state-changing frontend routes with the frontend's CSRF/origin checks. For direct browser
calls, keep the token in memory and send Bearer explicitly; backend cookies are never API credentials.
Do not put a session token in URLs.

## Requests, errors and media

Browser requests may send `Authorization`, `Content-Type` and `X-Timezone`. Preflight is handled
without authentication. Only the exact `FRONTEND_URL` gets CORS permission; credentialed CORS is
not enabled. Server-to-server Next.js requests do not need CORS. Send an IANA zone (for example
`Asia/Baku`) as `X-Timezone` to retain daily allowance behavior; absent/invalid zones use UTC.

```js
const response = await fetch(`${apiURL}/api/v1/me`, {
  headers: {
    Authorization: `Bearer ${token}`,
    "X-Timezone": Intl.DateTimeFormat().resolvedOptions().timeZone,
  },
  cache: "no-store",
});
const body = await response.json();
if (!response.ok) throw new Error(body.error.message);
```

Do not parse JSON for 204 responses. Errors normally use
`{"error":{"code":"invalid","message":"…","field":"…"}}`. Authentication errors are 401;
onboarding and permissions are 403; validation is 422; conflicting revisions are 409. Retry after
refreshing state when a draft/roadmap revision conflicts. Unknown API routes return JSON 404;
unsupported methods return JSON 405 with `Allow`. Health and cron errors remain plain text.

Paginated responses return `next`; send it unchanged as `?cursor=`. A missing `next` ends the list.
JSON bodies are limited to 1 MiB and reject unknown fields or trailing JSON values. Images use
multipart/form-data: `image` for kuki images, `photo` for avatars, and the fields documented for
book covers. Preserve the service's existing upload and pixel limits; let fetch set the multipart
boundary. Do not manually set Content-Type for FormData.

Avatar/cover URLs are absolute API URLs. Stored sanitized HTML, upload responses, and editor
`image_urls` retain `/media/…` paths. Resolve those against `APP_URL`, or provide a Next.js `/media/`
proxy; do not resolve them against the frontend accidentally. Draft images require the owner's
Bearer token: fetch them as blobs with Authorization and create/revoke object URLs, or stream them
through an authenticated Next.js server route. A plain cross-origin `<img>` cannot attach a Bearer
header. Do not use a public image optimizer/cache for private drafts. Published images remain public.

Render the server's sanitized HTML for kukis and roadmap steps. The frontend supplies presentation
for code highlighting/copy buttons, math, Mermaid, image previews and embeds. Structured content
(`Content` in OpenAPI) remains the editing format; do not send HTML as post content.

Use `Person.id` (user UUID) and `Read.id` (book club ULID) as stable keys. Profile and read
URLs still use handles and slugs. Club requests and members retain `user_id` with the same
value as their `id`.

## Search indexing

Profile, track and post GET responses always include a top-level `indexable` boolean, even
when signed out. Set `robots.index` in Next.js metadata from this value. Use the track
response for its roadmap too. A false value does not restrict access to the page.

## Feature mapping

| Existing experience | REST endpoints |
|---|---|
| Public feed and topic feed | `GET /api/v1/feed/public?topic=…` |
| Personal feed and follow prompts | `GET /api/v1/feed`, `POST /api/v1/follow-prompts/{track}` |
| Profile, standing, preferences, avatar | `/api/v1/me`, `/api/v1/me/avatar`, `/api/v1/colors` |
| Profiles and track pages | `/api/v1/users/{handle}`, `/api/v1/users/{handle}/tracks/{slug}` |
| Track create/edit/status and slug checks | `/api/v1/tracks`, `/api/v1/tracks/{id}`, `/status`, `/api/v1/slugs/{slug}` |
| Follow selections and followers | `/api/v1/users/{handle}/follows`, `/api/v1/tracks/{id}/follow`, `/followers`, `/api/v1/me/following` |
| Kuki create/read/edit/delete/restore | `/api/v1/posts`, `/api/v1/posts/{id}`, `/restore` |
| Reactions, saves and private Slop reasons | `/api/v1/posts/{id}/reaction`, `/save`, `/api/v1/me/saved`, `/api/v1/me/slop-reasons` |
| Editor pictures | `POST /api/v1/images`, `GET /media/{path}` |
| Draft sync, trash, restore, discard, publish | `/api/v1/drafts`, `/api/v1/drafts/{id}` and documented actions |
| Roadmaps, progress and composer step choices | `/api/v1/users/{handle}/tracks/{slug}/roadmap`, `/api/v1/tracks/{id}/roadmap`, `/api/v1/tracks/{id}/steps` |
| Book clubs, chapters, requests, membership | `/api/v1/reads` and documented read/chapter/member actions |
| Book lookup and hosting eligibility | `/api/v1/books/{isbn}`, `/api/v1/me/hosting` |
| Explore, topics, search | `/api/v1/explore`, `/api/v1/topics`, `/api/v1/search` |
| Notifications and preferences | `/api/v1/notifications`, `/api/v1/notifications/settings` |
| Invites and acceptance | `/api/v1/invites`, `/api/v1/invites/{code}`, `/accept` |
| Track RSS | `/api/v1/users/{handle}/tracks/{slug}/rss.xml` |

Preserve frontend page paths `/@{handle}`, `/@{handle}/{slug}`, `/p/{slug}`, `/invite/{code}` and
`/reads/{slug}` so shared links keep working. Proxy the old `/@{handle}/{slug}/rss.xml` frontend path
to the documented API RSS route. Next.js owns the sitemap, Open Graph images and tags,
robots.txt, verification files and legal pages.
The former production templates remain in the source repository for the frontend implementation.

Existing owner-only reaction/follower details, draft ownership, invitation limits, probation,
trust weighting, daily posting limits, folding/reopening and chapter schedules remain enforced
by the original Go services. No production schema or stored content is rewritten for this split.
