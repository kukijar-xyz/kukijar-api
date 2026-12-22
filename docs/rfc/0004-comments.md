# RFC 0004: Comments

- Status: Proposed
- Date: 2026-12-21. Updated 2026-12-22: rich text and pictures, from the new artboards.
- Design: "Kukijar — app design" canvas (https://claude.ai/artifact/V1GvCuPLpXZ8NqWhcZ48Ff). Artboards: Post, M-Post-Comments, Comments-Reply, Comments-Posted, Comments-React, Comments-Menu, Comments-Edit, Comments-Delete, Comments-Deleted, Comments-Author, Comments-Empty, Comments-SignedOut, Notifications-Comments, and the components Comments, M-Comments, CardActions. Each has mobile and dark versions.
- Readers: the backend agent (`kukijar-api`) and the frontend agent (Next.js). Section 4 is for the backend. Section 3 is for the frontend. Sections 1, 2 and 5 are for both.

## 1. Project overview

Readers can write comments on a kuki. Other readers can reply to a comment. This gives a place to talk about what a person learned.

```mermaid
flowchart TD
    K["Kuki"] --> C1["Comment (level 1)"]
    K --> C2["Comment (level 1)"]
    C1 --> R1["Reply (level 2)"]
    C1 --> R2["Reply (level 2)<br/>@name of R1's author"]
    C2 --> R3["Reply (level 2)"]
```

**Why:** People learn more when they talk about a kuki. Comments help the app grow.

**Out of scope:** Report, moderator tools, the iOS app, "Download your data" (not built yet).

| Word | Meaning |
|---|---|
| Comment | A level 1 message on a kuki |
| Reply | A level 2 message under a comment |
| Thread | One comment and all its replies |
| Author | The person who wrote the comment or reply |
| Kuki author | The person who wrote the kuki |
| Placeholder | An empty comment that holds the replies after a delete |
| Chunk | One part of a kuki: text, code, pictures and formulas. A comment is one chunk. |

## 2. Core requirements

### 2.1 Levels

- There are 2 levels only. A comment is level 1. A reply is level 2.
- A reply always has a comment as its parent. It never has a reply as its parent.
- To reply to a reply, the app adds the reply to the same thread. The text starts with `@name` of the other author.
- The API refuses a reply to a reply (422).
- A placeholder (a deleted comment that still has replies) can still get replies.

### 2.2 Who can do what

| Action | Signed out | Signed in | Author | Kuki author |
|---|---|---|---|---|
| Read comments | Yes | Yes | Yes | Yes |
| Write a comment or reply | No | Yes | Yes | Yes |
| React | No | Yes | Yes | Yes |
| Copy link | Yes | Yes | Yes | Yes |
| Edit | No | No | Yes | Only own |
| Delete | No | No | Yes | Only own |
| Remove | No | No | No | Yes, any comment on own kuki |

- People on probation can comment. There is no daily limit for anybody.
- Book club kukis follow the same rules. Any signed-in person can comment.
- Comments do not change trust. Reactions on comments do not change trust.

### 2.3 Content

A comment is **one kuki chunk** with fewer kinds of blocks. It uses the same content model, limits and HTML as a chunk of a kuki.

| Comment (level 1) | Reply (level 2) |
|---|---|
| Text: bold, italic, inline code, links, inline formulas (`$x^2$`), bulleted lists | Text: bold, italic, inline code |
| Blocks: code, picture, formula | Blocks: code, picture, formula |

- No quote and no diagram blocks.
- Markdown that a person types by hand works the same as the toolbar.
- The toolbar difference between comment and reply is only in the app. The API accepts the same content for both.
- Up to **1,000 characters**, counted like a kuki chunk: visible text, code and formula. Formatting marks, link addresses, line breaks and picture descriptions are free.
- Up to **1 picture**. A picture needs a description (alt text), up to 300 characters.
- A comment must have text or a block. A reply that has only `@name` and nothing more is refused.
- `@handle` can name any member. An unknown handle stays plain text.
- A handle inside code or a formula is not a mention.
- Signed-out writes get 401 from the API; the service itself answers 403 for no viewer, as `posts` does.

### 2.4 Order and loading

- Oldest first. No ranking.
- No counts anywhere. The app says "Show earlier replies", never "5 replies".
- The API sends 20 comments on each page. A "Show more comments" button loads the next 20.
- Each comment comes with its last 2 replies. "Show earlier replies" loads the rest of the thread.

### 2.5 Reactions

- The 5 good kinds: sweet, insight, dope, curious, learned. No slop.
- One reaction for each person on each comment. A person can change it or take it back.
- No numbers. The API sends the same `Reactions` shape as for kukis (top kinds, "Mostly …" line, the viewer's kind).
- Every person counts the same (no trust weight): `reactions.Summarize` gets counts as weights. A placeholder has no reactions; reacting to one answers 404.
- A reaction on a comment sends no notification.

### 2.6 Edit, delete and remove

- The author can edit at any time. The app shows "edited" with no time.
- An edit does not send mention notifications.
- Delete and remove erase the content from the database. They do not keep a copy. The picture file is deleted too (see 4.1).

```mermaid
flowchart TD
    A{"Delete or remove"} --> B{"Is it a comment<br/>with replies?"}
    B -->|yes| P["Keep an empty placeholder.<br/>Erase content and author.<br/>Replies stay."]
    B -->|no| G["Erase the row"]
    G --> L{"Was it the last reply<br/>under a placeholder?"}
    L -->|yes| GP["Erase the placeholder too"]
    L -->|no| E["Done"]
```

| | Author deletes | Kuki author removes |
|---|---|---|
| Menu item | Delete | Remove from my kuki |
| Confirm | "Delete your comment?" + " Replies stay." when it has replies | "Remove this comment?" + " Replies stay." when it has replies |
| Placeholder | "Comment deleted by its author" | "Comment removed by the kuki's author" |
| Notification to the comment author | — | None |

```mermaid
stateDiagram-v2
    [*] --> Live: post
    Live --> Live: edit (edited = true)
    Live --> Deleted: author deletes, has replies
    Live --> Removed: kuki author removes, has replies
    Live --> [*]: delete or remove, no replies
    Deleted --> [*]: last reply goes
    Removed --> [*]: last reply goes
```

### 2.7 The kuki and the account

| Event | Comments |
|---|---|
| Kuki is deleted | Hidden with the kuki. The comment API answers 404. |
| Kuki delete is undone (restore) | They come back, like reactions and saves. |
| Kuki is folded | No change. A reader who opens the kuki sees the comments and can add more. |
| Kuki is edited | No change. |
| Person deletes their account | Their comments are deleted with the rules in 2.6. Account delete is not built yet. When it is built, it must call the comments service first (see 4.1). |

The Delete kuki dialog must say: "Its comments go with it."

### 2.8 Links to a comment

- "Copy link" is on every comment, also your own. It gives the kuki URL with `?comment={id}`.
- The kuki page shows the linked thread first and marks the comment. The other comments load below as usual. The linked thread does not show again in the list.
- If the comment is gone, the page shows the kuki and the line "This comment is no longer here".

### 2.9 Notifications

| Event | Who gets it | Grouped by |
|---|---|---|
| New comment on a kuki | Kuki author | Kuki ("Tomás Ruiz, Jonas Weber and others commented on your kuki …") |
| New reply in a thread | Author of the comment (level 1) | Thread |
| `@handle` in a new comment or reply | The person named | Not grouped |
| Reaction on a comment | Nobody | — |
| Edit | Nobody | — |
| Remove | Nobody | — |

```mermaid
flowchart TD
    N["New comment or reply"] --> S["List the people to tell"]
    S --> K{"Level 1?"}
    K -->|yes| KA["+ kuki author (comment)"]
    K -->|no| CA["+ thread's comment author (reply)"]
    KA & CA --> M["+ each @handle (mention)"]
    M --> D["Remove the writer.<br/>Keep 1 notification for each person:<br/>mention, else reply, else comment."]
    D --> SW{"Recipient's<br/>Comments switch on?"}
    SW -->|yes| Notify["notifications.Notify"]
    SW -->|no| X["Nothing"]
```

- Nobody gets a notification about their own action.
- One person gets one notification for one event. A mention wins, then a reply, then a comment.
- Each row shows a plain-text excerpt of the newest comment in it (the app cuts it to 2 lines), and a Reply button.
- A new switch in notification settings: **Comments and replies** ("Comments on my kukis, replies and mentions"). It is on by default. It covers all 3 kinds.
- If the writer deletes a comment, the system takes it out of its notifications. A notification with nobody left in it goes away.
- The notification takes the reader to the comment link (2.8).

## 3. Core features (frontend)

| Screen | Artboard | Content |
|---|---|---|
| Kuki page | Post, M-Post | Comments under the kuki. Composer at the top for signed-in people. |
| Mobile comments | M-Post-Comments | Comments on their own screen. The composer is at the bottom. |
| Composer | Comments (component) | Rich text box. **+** menu: Code, Picture, Formula. Then Bold, Italic, Code in a sentence. Level 1 also has Link, Math in a sentence, List. Comment button is off while the box is empty or holds only `@name`. |
| Reply | Comments-Reply, Comments-Posted | Reply to a reply stays on level 2 and starts with `@name`. The new reply is marked. |
| React | Comments-React | The 5 good kinds. |
| Own comment menu | Comments-Menu | ⋯ → Copy link, Edit, Delete |
| Edit | Comments-Edit | Inline edit with the same toolbar. "edited" after save. |
| Delete confirm | Comments-Delete | Inline confirm (2.6). |
| Placeholder | Comments-Deleted | Text from 2.6. Replies stay. |
| Kuki author menu | Comments-Author | ⋯ → Copy link, Remove from my kuki |
| Other menu | — | ⋯ → Copy link |
| Author badge | Comments (component) | "Author" next to the name when `kuki_author` is true. |
| No comments | Comments-Empty | Empty state. |
| Signed out | Comments-SignedOut | Read only. "Anyone can read comments. Members can write them." + Sign in. |
| Card actions | CardActions | React, Comment, Save, Share on Feed, Home, Fold and BookChapter. Comment shows no number and opens the kuki page at the comments. |
| Notifications | Notifications-Comments | Comment, reply and mention rows with excerpt and Reply. The Comments and replies switch. |
| Delete kuki dialog | Post-Author | Add: "Its comments go with it." |

- The app sends the content as one chunk (`ChunkContent`), the same shape as the kuki composer. Pictures upload first with `POST /api/v1/images`, as for kukis.
- Show the `html` from the API. Do not render the content in the browser.
- Use the error toast for a failed post, edit, delete or reaction.
- The 1,000-character limit shows inline under the composer. Count it the same way as the kuki composer (`editor.js`).
- The `actions` list in each comment says which ⋯ items to show besides Copy link. The app does not work out permissions itself.

**Design changes needed:** the artboards still show "Report to moderators" in the ⋯ menus and a "reacted to your comment" notification. Both are out of this release. Remove them from the designs.

## 4. Core components (backend)

### 4.1 Data model

One goose migration, `00033_comments.sql` (00032 was taken by the book clubs switch). It adds tables and columns. It changes no existing rows.

```mermaid
erDiagram
    posts ||--o{ comments : has
    comments ||--o{ comments : "parent_id (replies)"
    users ||--o{ comments : writes
    comments ||--o{ comment_reactions : gets
    users ||--o{ comment_reactions : gives
    comments ||--o| post_images : "comment_id"
    comments ||--o{ notifications : "comment_id"
```

```sql
CREATE TABLE comments (
    id         text PRIMARY KEY,                                   -- ULID, so id order = time order
    post_id    text NOT NULL REFERENCES posts (id) ON DELETE CASCADE,
    parent_id  text REFERENCES comments (id) ON DELETE CASCADE,    -- NULL = level 1
    author_id  uuid REFERENCES users (id) ON DELETE SET NULL,      -- NULL on a placeholder
    content    jsonb,                                              -- one ChunkContent; NULL on a placeholder
    body_md    text NOT NULL DEFAULT '',                           -- for mentions and the notification excerpt
    body_html  text NOT NULL DEFAULT '',                           -- sanitized, as for kuki chunks
    state      text NOT NULL DEFAULT 'live' CHECK (state IN ('live', 'deleted', 'removed')),
    edited_at  timestamptz,
    created_at timestamptz NOT NULL DEFAULT now(),
    -- A live comment has an author and content; a placeholder has neither.
    -- So an account delete fails until the comments service has handled that person's comments.
    CHECK ((state = 'live') = (author_id IS NOT NULL AND content IS NOT NULL))
);
CREATE INDEX comments_thread ON comments (post_id, parent_id, id);
CREATE INDEX comments_author ON comments (author_id) WHERE author_id IS NOT NULL;

CREATE TABLE comment_reactions (
    user_id    uuid NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    comment_id text NOT NULL REFERENCES comments (id) ON DELETE CASCADE,
    kind       text NOT NULL CHECK (kind IN ('sweet', 'insight', 'dope', 'curious', 'learned')),
    created_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (user_id, comment_id)
);
CREATE INDEX comment_reactions_comment ON comment_reactions (comment_id);

ALTER TABLE comments ENABLE ROW LEVEL SECURITY;
ALTER TABLE comment_reactions ENABLE ROW LEVEL SECURITY;

-- A picture belongs to a kuki or to a comment. Unlinked pictures are pruned by the daily job.
ALTER TABLE post_images ADD COLUMN comment_id text REFERENCES comments (id) ON DELETE SET NULL;
CREATE INDEX post_images_comment ON post_images (comment_id) WHERE comment_id IS NOT NULL;

ALTER TABLE notifications ADD COLUMN comment_id text REFERENCES comments (id) ON DELETE CASCADE;
ALTER TABLE users ADD COLUMN notify_comments bool NOT NULL DEFAULT true;
-- Add 'comment', 'reply', 'mention' to notifications_kind_check (copy the list from 00030 and add 3).
```

- Only level 2 under level 1: the service checks that the parent has `parent_id IS NULL` and the same `post_id`.
- A placeholder sets `content = NULL`, `body_md = ''`, `body_html = ''`, `author_id = NULL`, `state = 'deleted'` or `'removed'`. It deletes its reactions and sets `comment_id = NULL` on its picture.
- Pictures: `StaleImages` in `media` also needs `comment_id IS NULL`. Then an unlinked comment picture is deleted from the bucket by the next daily prune.
- Mentions are not stored. The service finds them in the text blocks when it writes and when it reads.
- Comment reactions have no `weight`, because comments do not change trust.
- Kuki soft delete (`posts.deleted_at`) hides comments. The rows stay, so restore brings them back.
- The Down migration deletes the 3 notification kinds, drops the new columns, then drops the tables.

### 4.2 Go packages

```mermaid
flowchart LR
    api["adapter/api/comments.go"] --> comments["feature/comments"]
    comments -->|"RenderChunk"| posts["feature/posts"]
    comments --> notifications["feature/notifications"]
    comments -.->|"reads users"| db[(Postgres)]
```

| Package | Change |
|---|---|
| `comments` (new) | `List`, `Thread`, `Replies`, `Create`, `Edit`, `Delete`, `React`, `Unreact`, `DeleteAllBy` (for account delete later). Own `queries.sql` and `sqlc.yaml` entry. |
| `posts` | Add an exported `RenderChunk(ctx, authorID, ChunkContent) (md, html string, imageIDs []string, err error)`: block types, length, picture checks, Markdown and sanitized HTML for one chunk. `prepare` shares its parts (`picturePaths`, `renderChunk`) and keeps looking up every picture of a kuki in one query, inside its transaction, so kukis do not change. No other change. |
| `notifications` | 3 new kinds: `comment` (group = post id), `reply` (group = level 1 comment id), `mention` (no group). `Event` gets `CommentID` and `ThreadID` (the level 1 comment, for a reply's group). A grouped row points at its newest comment. The `notify_comments` switch. `Item` gets `CommentID` and a plain-text `Excerpt`. `Retract` takes a kind; `RetractComment` takes an erased comment out before its row goes (the foreign key cascade would drop a whole grouped row): its mentions go, its writer leaves the group unless they have another live comment in it, and the row shows the group's newest other comment or goes. |
| `media` | `StaleImages` skips pictures with a `comment_id`. |
| `api` | `comments.go` handlers. Routes in the API router. `openapi.yaml` updated, with `comments` in `NotificationSettings`. |
| `feed` | No change. |

- `comments.Create` and `Edit` check the block types (text, code, picture, formula), at most 1 picture, and "more than a leading `@name`". Then they call `posts.RenderChunk` and link the picture with `comment_id`.
- `Delete` decides "delete" or "remove" from the viewer: the author deletes; the kuki author removes. Anybody else gets 403.
- `Create` calls `notifications.Notify` in the same transaction.
- `Delete` (and `DeleteAllBy`) calls `RetractComment` in the same transaction, before the row is erased, for a delete and a remove alike.

### 4.3 API

All paths are under `/api/v1/`. GET works signed out. Other methods need a signed-in person.

| Method and path | Does |
|---|---|
| `GET posts/{id}/comments?cursor=&comment=` | 20 level 1 comments, oldest first, each with its last 2 replies. With `comment`, the answer also has `linked`: that thread, or `linked_gone: true`. A linked reply is always shown: the thread's replies start at it. The linked thread is still in the pages; the app leaves it out there. |
| `GET comments/{id}/replies?cursor=` | Earlier replies of one thread: up to 20 older than `cursor` (the oldest reply the app shows, then `next`), oldest first. |
| `POST posts/{id}/comments` | Body `{content, parent_id?}`. `content` is one `ChunkContent`. Writes a comment, or a reply when `parent_id` is set. 201 with the `Comment`. |
| `PUT comments/{id}` | Body `{content}`. Author only. 200 with the `Comment`. |
| `DELETE comments/{id}` | Author deletes, kuki author removes. 204. |
| `PUT comments/{id}/reaction` | Body `{kind}`. 200 with `Reactions`. |
| `DELETE comments/{id}/reaction` | 200 with `Reactions`. |

`Comment` schema:

```yaml
Comment:
  type: object
  properties:
    id: { type: string }
    parent_id: { type: [string, "null"] }
    state: { type: string, enum: [live, deleted, removed] }
    author: { oneOf: [{ $ref: "#/components/schemas/Person" }, { type: "null" }], description: Null on a placeholder. }
    kuki_author: { type: boolean, description: The author also wrote the kuki. Shows the Author badge. }
    html: { type: string, description: Sanitized HTML, as for kuki chunks. Empty on a placeholder. }
    content: { $ref: "#/components/schemas/ChunkContent", description: Only when the viewer can edit, to fill the edit box. }
    image_urls: { type: object, additionalProperties: { type: string }, description: With content. Picture id to its /media/ path. }
    mentions: { type: array, items: { type: string }, description: Handles in the text that are real members. The app links only these. }
    edited: { type: boolean }
    created_at: { type: string, format: date-time }
    reactions: { $ref: "#/components/schemas/Reactions" }
    actions: { type: array, items: { type: string, enum: [edit, delete, remove] }, description: What the viewer can do. Copy link is always there. }
    replies: { type: array, items: { $ref: "#/components/schemas/Comment" }, description: Level 1 only. The last 2. }
    earlier: { type: boolean, description: Level 1 only. True when older replies exist; show "Show earlier replies". }
```

Errors:

| Case | Status |
|---|---|
| Kuki or comment not found, or kuki deleted | 404 |
| Signed out on a write | 401 |
| Edit or delete by somebody else; remove by somebody who is not the kuki author | 403 |
| Empty; only `@name`; over 1,000 characters; quote or diagram block; more than 1 picture; picture not uploaded or not yours; description over 300 characters; parent is a reply; parent on another kuki; edit of a placeholder; slop on a comment | 422 |

### 4.4 Success measures

- Main measure: the percentage of kukis with 1 or more comments from somebody who is not the kuki author.
- Health: the percentage of comments that get a reply; the percentage of commenters on probation who become full members.
- Frontend PostHog events: `comment_posted` (`reply: bool`, `probation: bool`, `blocks: [code, picture, formula]`), `comment_edited`, `comment_deleted` (`removed: bool`), `comment_reacted`, `comment_link_copied`.

## 5. App and user flow

```mermaid
sequenceDiagram
    actor R as Reader
    participant W as Web app
    participant A as API
    participant DB as Postgres
    actor KA as Kuki author
    R->>W: Open kuki page
    W->>A: GET /posts/{id}/comments
    A-->>W: 20 comments (html), last 2 replies each
    R->>W: Write comment with a picture and @ana
    W->>A: POST /images (picture stored by kukijar-web)
    A-->>W: image id
    W->>A: POST /posts/{id}/comments {content}
    A->>DB: Insert comment, link picture, notifications (1 transaction)
    A-->>W: 201 Comment
    DB-->>KA: "comment" notification (switch on)
    Note over DB: @ana gets a "mention" notification
    KA->>W: ⋯ → Remove from my kuki
    W->>A: DELETE /comments/{id}
    A->>DB: Placeholder or erase, unlink picture, retract notifications
    A-->>W: 204
    Note over DB: Daily prune deletes the unlinked picture file
```

## 6. Tech stack

No new dependencies.

| Layer | Use |
|---|---|
| Go, `net/http` | API handlers |
| Postgres, pgx, sqlc, goose | 2 tables, 4 columns, 1 migration |
| goldmark, bluemonday (via `posts` and `platform/markdown`) | Comment HTML, the same as kuki chunks |
| S3 bucket, `media` | Comment pictures, the same as kuki pictures |
| Next.js | Comment list, composer, menus, notifications |
| Frontend PostHog | Events |

## 7. Implementation plan

Make one PR for each phase. Use rebase merge.

```mermaid
flowchart LR
    P0["0 RenderChunk"] --> P1["1 Comments core"]
    P1 --> P2["2 Reactions"]
    P1 --> P3["3 Notifications"]
    P2 & P3 --> P4["4 Web app"]
```

| Phase | Content | Tests against Postgres |
|---|---|---|
| 0. RenderChunk (API) | Move the one-chunk work out of `posts.prepare` into `RenderChunk`. No change in behaviour. | The existing `posts` tests pass unchanged. |
| 1. Comments core (API) | Migration, `comments` service, list, thread, replies, create, edit, delete, remove, pictures, `StaleImages` change, OpenAPI | No reply to a reply. Parent on another kuki. 1,000 limit counted like a chunk. No quote or diagram. 1 picture only. Picture of another person. Only `@name` refused. Edit by somebody else. Remove only by the kuki author. Placeholder only with replies. Last reply erases the placeholder. Delete unlinks the picture and the prune deletes it. Deleted kuki gives 404; restore brings comments back. Folded kuki still works. Paging: 20 a page, last 2 replies, `earlier`. Linked thread and `linked_gone`. |
| 2. Reactions (API) | `comment_reactions`, react, unreact | No slop. One reaction for each person. No trust change. Reactions go with a placeholder. |
| 3. Notifications (API) | 3 kinds, `comment_id`, excerpt, mentions, switch, retract | No self notification. One notification for each person (mention wins). Unknown handle sends nothing. Handle in code or formula sends nothing. Edit sends nothing. Switch off sends nothing. Delete retracts. |
| 4. Web app | Screens in section 3, Delete kuki dialog line, PostHog events | Browser test: desktop, mobile, light, dark, signed out |

## 8. Open points

- Report and moderation: a later RFC. It should cover kukis and comments.
- Account delete: when it is built, it must call `comments.DeleteAllBy` before it deletes the user (the CHECK in 4.1 forces this).
