# RFC 0004: Comments

- Status: Proposed
- Date: 2026-12-21
- Design: "Kukijar — app design" canvas (https://claude.ai/artifact/V1GvCuPLpXZ8NqWhcZ48Ff). Artboards: Post-Comments, Comments-Reply, Comments-Posted, Comments-React, Comments-Menu, Comments-Edit, Comments-Delete, Comments-Deleted, Comments-Author, Comments-Empty, Comments-SignedOut, FeedCard-Comment, Notifications-Comments, Comments (component). Each has mobile and dark versions.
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

## 2. Core requirements

### 2.1 Levels

- There are 2 levels only. A comment is level 1. A reply is level 2.
- A reply always has a comment as its parent. It never has a reply as its parent.
- To reply to a reply, the app adds the reply to the same thread. The text starts with `@name` of the other author.
- The API refuses a reply to a reply (422).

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

### 2.3 Text

- Plain text. 1 to 1,000 characters after trim.
- The app shows `` `code` `` as code and `@handle` as a link.
- `@handle` can name any member. An unknown handle stays plain text.
- A handle inside `` `code` `` is not a mention.

### 2.4 Order and loading

- Oldest first. No ranking.
- No counts anywhere. The app says "Show earlier replies", never "5 replies".
- The API sends 20 comments on each page. A "Show more comments" button loads the next 20.
- Each comment comes with its last 2 replies. "Show earlier replies" loads the rest of the thread.

### 2.5 Reactions

- The 5 good kinds: sweet, insight, dope, curious, learned. No slop.
- One reaction for each person on each comment. A person can change it or take it back.
- No numbers. The API sends the same `Reactions` shape as for kukis (top kinds, "Mostly …" line, the viewer's kind).
- A reaction on a comment sends no notification.

### 2.6 Edit, delete and remove

- The author can edit at any time. The app shows "edited" with no time.
- An edit does not send mention notifications.
- Delete and remove erase the text from the database. They do not keep a copy.

```mermaid
flowchart TD
    A{"Delete or remove"} --> B{"Is it a comment<br/>with replies?"}
    B -->|yes| P["Keep an empty placeholder.<br/>Erase text and author.<br/>Replies stay."]
    B -->|no| G["Erase the row"]
    G --> L{"Was it the last reply<br/>under a placeholder?"}
    L -->|yes| GP["Erase the placeholder too"]
    L -->|no| E["Done"]
```

- The placeholder says "This comment was deleted" after a delete. It says "Removed by the author" after a remove.
- The author of a removed comment gets no notification.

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

- "Copy link" gives the kuki URL with `?comment={id}`.
- The kuki page shows the linked thread first and marks the comment. The other comments load below as usual. The linked thread does not show again in the list.
- If the comment is gone, the page shows the kuki and the line "This comment is no longer here".

### 2.9 Notifications

| Event | Who gets it | Grouped by |
|---|---|---|
| New comment on a kuki | Kuki author | Kuki ("Ana and 2 others commented on …") |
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
    D --> Notify["notifications.Notify"]
```

- Nobody gets a notification about their own action.
- One person gets one notification for one event. A mention wins, then a reply, then a comment.
- If the writer deletes a comment, the system takes it out of its notifications. A notification with nobody left in it goes away.
- The notification takes the reader to the comment link (2.8).

## 3. Core features (frontend)

| Screen | Artboard | Content |
|---|---|---|
| Kuki page, comments | Post-Comments, M-Post-Comments | Comments under the kuki. Composer at the top for signed-in people. |
| Mobile comment button | M-Post-CommentButton | Button opens the comments. |
| Reply | Comments-Reply, Comments-Posted | Reply to a reply stays on level 2 and starts with `@name`. |
| React | Comments-React | The 5 good kinds. |
| Own comment menu | Comments-Menu | ⋯ → Edit, Delete |
| Edit | Comments-Edit | Inline edit. "edited" label after save. |
| Delete confirm | Comments-Delete | Confirm step. |
| Placeholder | Comments-Deleted | "This comment was deleted" or "Removed by the author". Replies stay. |
| Kuki author menu | Comments-Author | ⋯ → Copy link, Remove |
| Other menu | — | ⋯ → Copy link. **No Report** in this release. |
| No comments | Comments-Empty | Empty state. |
| Signed out | Comments-SignedOut | Read only. Sign-in prompt in place of the composer. |
| Feed card | FeedCard-Comment | Only a Comment button. No number. Opens the kuki page at the comments. |
| Notifications | Notifications-Comments | Comment, reply and mention rows. |
| Delete kuki dialog | Post-Author | Add: "Its comments go with it." |

- Use the error toast for a failed post, edit, delete or reaction.
- The 1,000-character limit shows inline under the composer.
- The `actions` list in each comment says which ⋯ items to show. The app does not work out permissions itself.

## 4. Core components (backend)

### 4.1 Data model

One goose migration, `00032_comments.sql`. It adds tables and a column. It changes no existing rows.

```mermaid
erDiagram
    posts ||--o{ comments : has
    comments ||--o{ comments : "parent_id (replies)"
    users ||--o{ comments : writes
    comments ||--o{ comment_reactions : gets
    users ||--o{ comment_reactions : gives
    comments ||--o{ notifications : "comment_id"
```

```sql
CREATE TABLE comments (
    id         text PRIMARY KEY,                                   -- ULID, so id order = time order
    post_id    text NOT NULL REFERENCES posts (id) ON DELETE CASCADE,
    parent_id  text REFERENCES comments (id) ON DELETE CASCADE,    -- NULL = level 1
    author_id  uuid REFERENCES users (id) ON DELETE SET NULL,      -- NULL on a placeholder
    body       text NOT NULL DEFAULT '' CHECK (length(body) <= 1000),
    state      text NOT NULL DEFAULT 'live' CHECK (state IN ('live', 'deleted', 'removed')),
    edited_at  timestamptz,
    created_at timestamptz NOT NULL DEFAULT now(),
    -- A live comment has an author and text; a placeholder has neither.
    -- So an account delete fails until the comments service has handled that person's comments.
    CHECK ((state = 'live') = (author_id IS NOT NULL AND body <> ''))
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

ALTER TABLE notifications ADD COLUMN comment_id text REFERENCES comments (id) ON DELETE CASCADE;
-- Add 'comment', 'reply', 'mention' to notifications_kind_check (copy the list from 00030 and add 3).
```

- Only level 2 under level 1: the service checks that the parent has `parent_id IS NULL` and the same `post_id`.
- A placeholder sets `body = ''`, `author_id = NULL`, `state = 'deleted'` or `'removed'`, and deletes its reactions.
- Mentions are not stored. The service finds them in `body` when it writes and when it reads.
- Comment reactions have no `weight`, because comments do not change trust.
- Kuki soft delete (`posts.deleted_at`) hides comments. The rows stay, so restore brings them back.
- The Down migration deletes the 3 notification kinds, drops the column, then drops the tables.

### 4.2 Go packages

```mermaid
flowchart LR
    api["adapter/api/comments.go"] --> comments["feature/comments"]
    comments --> notifications["feature/notifications"]
    comments -.->|"reads posts, users"| db[(Postgres)]
```

| Package | Change |
|---|---|
| `comments` (new) | `List`, `Thread`, `Replies`, `Create`, `Edit`, `Delete`, `React`, `Unreact`, `DeleteAllBy` (for account delete later). Own `queries.sql` and `sqlc.yaml` entry. |
| `notifications` | 3 new kinds: `comment` (group = post id), `reply` (group = level 1 comment id), `mention` (no group). `Event` gets `CommentID`. `Retract` takes a kind, so a comment delete can take the writer out. |
| `api` | `comments.go` handlers. Routes in the API router. `openapi.yaml` updated. |
| `posts`, `feed` | No change. |

- `Delete` decides "delete" or "remove" from the viewer: the author deletes; the kuki author removes. Anybody else gets 403.
- `Create` calls `notifications.Notify` in the same transaction.
- `Delete` calls `Retract` in the same transaction, for the comment, reply and mention notifications of that comment.

### 4.3 API

All paths are under `/api/v1/`. GET works signed out. Other methods need a signed-in person.

| Method and path | Does |
|---|---|
| `GET posts/{id}/comments?cursor=&comment=` | 20 level 1 comments, oldest first, each with its last 2 replies. With `comment`, the answer also has `linked`: that thread, or `linked_gone: true`. |
| `GET comments/{id}/replies?cursor=` | Earlier replies of one thread, oldest first, 20 at a time. |
| `POST posts/{id}/comments` | Body `{text, parent_id?}`. Writes a comment, or a reply when `parent_id` is set. 201 with the `Comment`. |
| `PUT comments/{id}` | Body `{text}`. Author only. 200 with the `Comment`. |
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
    text: { type: string, description: Empty on a placeholder. }
    mentions: { type: array, items: { type: string }, description: Handles in text that are real members. The app links only these. }
    edited: { type: boolean }
    created_at: { type: string, format: date-time }
    reactions: { $ref: "#/components/schemas/Reactions" }
    actions: { type: array, items: { type: string, enum: [edit, delete, remove] }, description: What the viewer can do. }
    replies: { type: array, items: { $ref: "#/components/schemas/Comment" }, description: Level 1 only. The last 2. }
    earlier: { type: boolean, description: Level 1 only. True when older replies exist; show "Show earlier replies". }
```

Errors:

| Case | Status |
|---|---|
| Kuki or comment not found, or kuki deleted | 404 |
| Signed out on a write | 401 |
| Edit or delete by somebody else; remove by somebody who is not the kuki author | 403 |
| Text empty or over 1,000 characters; parent is a reply; parent on another kuki; edit of a placeholder; slop on a comment | 422 |

### 4.4 Success measures

- Main measure: the percentage of kukis with 1 or more comments from somebody who is not the kuki author.
- Health: the percentage of comments that get a reply; the percentage of commenters on probation who become full members.
- Frontend PostHog events: `comment_posted` (`reply: bool`, `probation: bool`), `comment_edited`, `comment_deleted` (`removed: bool`), `comment_reacted`.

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
    A-->>W: 20 comments, last 2 replies each
    R->>W: Write comment with @ana
    W->>A: POST /posts/{id}/comments
    A->>DB: Insert comment + notifications (1 transaction)
    A-->>W: 201 Comment
    DB-->>KA: "comment" notification
    DB-->>R: (no notification to self)
    Note over DB: @ana gets a "mention" notification
    KA->>W: ⋯ → Remove
    W->>A: DELETE /comments/{id}
    A->>DB: Placeholder or erase, retract notifications
    A-->>W: 204
```

## 6. Tech stack

No new dependencies.

| Layer | Use |
|---|---|
| Go, `net/http` | API handlers |
| Postgres, pgx, sqlc, goose | 2 tables, 1 column, 1 migration |
| Next.js | Comment list, composer, menus, notifications |
| Frontend PostHog | Events |

## 7. Implementation plan

Make one PR for each phase. Use rebase merge.

```mermaid
flowchart LR
    P1["1 Comments core"] --> P2["2 Reactions"]
    P1 --> P3["3 Notifications"]
    P1 --> P4["4 Web app"]
    P2 & P3 --> P4
```

| Phase | Content | Tests against Postgres |
|---|---|---|
| 1. Comments core (API) | Migration, `comments` service, list, thread, replies, create, edit, delete, remove, OpenAPI | No reply to a reply. Parent on another kuki. 1,000 limit. Edit by somebody else. Remove only by the kuki author. Placeholder only with replies. Last reply erases the placeholder. Deleted kuki gives 404; restore brings comments back. Folded kuki still works. Paging: 20 a page, last 2 replies, `earlier`. Linked thread and `linked_gone`. |
| 2. Reactions (API) | `comment_reactions`, react, unreact | No slop. One reaction for each person. No trust change. Reactions go with a placeholder. |
| 3. Notifications (API) | 3 kinds, `comment_id`, mentions, retract | No self notification. One notification for each person (mention wins). Unknown handle sends nothing. Handle in code sends nothing. Edit sends nothing. Delete retracts. |
| 4. Web app | Screens in section 3, Delete kuki dialog line, PostHog events | Browser test: desktop, mobile, light, dark, signed out |

## 8. Open points

- Report and moderation: a later RFC. It should cover kukis and comments.
- A switch in notification settings for comments: not in this release. Add one if people find comment notifications too many.
- Account delete: when it is built, it must call `comments.DeleteAllBy` before it deletes the user (the CHECK in 4.1 forces this).
