# RFC 0003: Book clubs

- Status: Implemented
- Date: 2026-12-12. Updated 2026-12-13: no reader pass, because everyone can post.
- Design: "Kukijar — app design" canvas (https://claude.ai/artifact/V1GvCuPLpXZ8NqWhcZ48Ff). Artboards: BookClub, BookClub-Join, BookChapter, BookStart, with mobile and dark versions.
- Built in six phases, 2026-12-12 to 2026-12-13. The Reads page and the ISBN field were designed during the build. Host tools have no artboard.

## 1. Project overview

A book club is a shared read of one book. A full member is the host. The host gives the chapters and a pace. People ask to join. The host approves them.

Each member gets a track. The roadmap of the track is the list of chapters. Members post kukis to chapters. A chapter page shows the kukis of all members.

```mermaid
flowchart LR
    Club["Club<br/>book, chapters, pace"] --> Ch["Chapter 1..40"]
    Club --> M1["Member A"] & M2["Member B"]
    M1 --> T1["Track A<br/>roadmap = chapters"]
    M2 --> T2["Track B<br/>roadmap = chapters"]
    T1 --> K1["Kukis"]
    T2 --> K2["Kukis"]
    K1 & K2 -.->|"shown on"| CP["Chapter page"]
    Ch --> CP
```

**Why:** People read hard books with others in Discord or Goodreads. A club keeps this work in Kukijar.

**Out of scope:** private clubs, chat, the iOS app and `/api/v1/`.

| Word | Meaning |
|---|---|
| Club, read | A shared read of one book |
| Host | The full member (off probation) who starts the read |
| Member | A person that the host approves. The host is a member. |
| Chapter | One step of the club roadmap |
| Open chapter | A chapter on or after its open date |
| Request | An ask to join, with an answer to the host question |

## 2. Core requirements

### 2.1 Limits

| Item | Limit |
|---|---|
| Host | Full member, trust 0.8 or more (Steady or Trusted) |
| Active reads for each host | 1 |
| Chapters | 1 to 40 |
| Members | 30. 50 if the host trust is 1.5 or more (Trusted) at the start. |
| Host question | 1, 1 to 200 characters |

- The host is one of the members. Pending requests are not members.
- The cap does not change after the start.

### 2.2 Schedule

- Pace: 7 or 14 days.
- Chapter N opens on `start + (N − 1) × pace`.
- The read ends one pace after the last chapter opens.
- Members post only to open chapters.

```mermaid
gantt
    title Example: 4 chapters, pace 14 days
    dateFormat YYYY-MM-DD
    axisFormat %b %d
    Chapter 1 :2027-01-11, 14d
    Chapter 2 :2027-01-25, 14d
    Chapter 3 :2027-02-08, 14d
    Chapter 4 :2027-02-22, 14d
    Read ends :milestone, 2027-03-08, 0d
```

### 2.3 Requests

```mermaid
stateDiagram-v2
    [*] --> Pending: ask to join + answer
    Pending --> Member: host approves
    Pending --> Declined: host declines (no notification)
    Declined --> Pending: ask again after 7 days
    Declined --> Blocked: 2nd decline
    Member --> [*]: leave, removal
```

- People ask until the last chapter opens.
- A late member gets all chapters that are open.
- Only the host sees the answers. The system deletes an answer when the host decides.
- When the club is full, the host cannot approve.

### 2.4 Probation

Everyone can post (migration `00029_open_posting`), so a club gives no special permission to post.

- People on probation join like everyone else. The daily probation cap applies to them as usual.
- Kukis on a club track count for the usual probation checks.

### 2.5 Club track

- The club controls the roadmap. The member cannot change it.
- The host can rename a chapter at any time.
- The host can add or move a chapter before it opens.
- The host cannot delete a chapter that has kukis.
- Each kuki on a club track must have a chapter.
- Members do not check chapters.

### 2.6 Leave, removal and end

| Event | Track | Kukis on chapter pages | Chapters | Requests |
|---|---|---|---|---|
| Member leaves | Normal track, own roadmap | Removed | — | — |
| Host removes member | Normal track, own roadmap | Removed | — | — |
| Read ends on schedule | Stays in club | Stay | All open | Closed |
| Host ends early | Stays in club | Stay | All open now | Closed |
| Host deletes account or trust < 0.8 | Stays in club | Stay | Schedule continues | Closed |

- The host cannot leave. Nobody can delete a read.

### 2.7 Book data

```mermaid
flowchart LR
    ISBN["Host types or pastes<br/>a whole ISBN"] --> OL{"Open Library<br/>timeout 5 s"}
    OL -->|found| Fill["Fill title, authors,<br/>cover, chapters"]
    OL -->|not found, error| Hand
    Fill --> Hand["Host fills the empty fields"]
    Hand --> Cover{"Cover?"}
    Cover -->|"upload, else<br/>Open Library's"| Bucket["Copy to our bucket"]
    Cover -->|no| Drawn["Drawn cover"]
```

- Use only Open Library. It is free and has no key.
- The lookup starts by itself when the field holds a whole ISBN. There is no Look up button. It fills only empty fields.
- If the edition has no authors, use the authors of its work.
- A cover the host uploads comes first. If the Open Library cover fails, the page draws one; the read still starts.
- Open Library often has no chapters. New books are often not there. The manual form must be easy.
- Pages do not link to Open Library.

### 2.8 Visibility and notifications

- Club pages, chapter pages and club kukis are public.
- Club kukis show in feeds, search and topics.
- Only the host sees requests.

| Event | Recipient |
|---|---|
| Ask to join | Host |
| Approved | Person |
| Removed | Person |
| Chapter opens | All members |

The daily cron job sends "chapter opens".

## 3. Core features

| Screen | Artboard | Content |
|---|---|---|
| Reads | Reads | Nav item. Open reads: book, host, current chapter, places. **Start a read**. |
| Start a read | BookStart | ISBN, title, authors, cover, chapters, start, pace, question, topics, host track name. End date line. Reason if the person cannot host. |
| Club page | BookClub | Book, host, schedule, "N reading · M places", chapter list. |
| Join dialog | BookClub-Join | Host question, answer, track name. |
| Host tools | None (BookClub style) | On the club page, host only: requests, members, edit chapters, end read. |
| Chapter page | BookChapter | Dates, kuki count, **Post a kuki to this chapter**, previous and next, kukis of current members. |
| Composer | Compose-Step | Only open chapters. A chapter is necessary. |

Club page button:

```mermaid
flowchart TD
    S{"Viewer"} -->|member| R["Reading · your track"]
    S -->|request pending| Q["Requested"]
    S -->|club full| F["Full"]
    S -->|last chapter open| C["Requests closed"]
    S -->|other| J["Join this read"]
```

**Not in this release:** iOS and API, private clubs, host handover, more than 1 active read, dates for each chapter, spoiler hiding, paid book data.

## 4. Core components

### 4.1 Data model

One goose migration, `00030_clubs.sql`. It adds tables and columns. It does not change existing rows.

```mermaid
erDiagram
    users ||--o{ clubs : hosts
    clubs ||--|{ club_chapters : has
    clubs ||--o{ club_members : has
    clubs ||--o{ club_requests : gets
    users ||--o{ club_members : is
    club_members ||--|| tracks : owns
    tracks ||--o| roadmaps : has
    roadmaps ||--|{ roadmap_steps : has
    club_chapters ||--o{ roadmap_steps : "chapter_id"
    roadmap_steps ||--o{ posts : "step_id"
```

```sql
CREATE TABLE clubs (
    id         text PRIMARY KEY,                -- ULID
    slug       text NOT NULL UNIQUE,
    host_id    text REFERENCES users (id) ON DELETE SET NULL,
    title      text NOT NULL CHECK (length(title) BETWEEN 1 AND 200),
    authors    text NOT NULL DEFAULT '' CHECK (length(authors) <= 200),
    isbn       text,
    cover_path text,
    question   text NOT NULL CHECK (length(question) BETWEEN 1 AND 200),
    starts_on  date NOT NULL,
    pace_days  int  NOT NULL CHECK (pace_days IN (7, 14)),
    cap        int  NOT NULL CHECK (cap IN (30, 50)),
    ended_at   timestamptz,                     -- set on early end
    created_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE club_chapters (
    id       text PRIMARY KEY,
    club_id  text NOT NULL REFERENCES clubs (id) ON DELETE CASCADE,
    position int  NOT NULL CHECK (position BETWEEN 1 AND 40),
    title    text NOT NULL CHECK (length(title) BETWEEN 1 AND 80),
    UNIQUE (club_id, position) DEFERRABLE INITIALLY DEFERRED
);

CREATE TABLE club_members (
    club_id   text NOT NULL REFERENCES clubs (id) ON DELETE CASCADE,
    user_id   text NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    track_id  text NOT NULL UNIQUE REFERENCES tracks (id) ON DELETE CASCADE,
    joined_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (club_id, user_id)
);

CREATE TABLE club_requests (
    club_id    text NOT NULL REFERENCES clubs (id) ON DELETE CASCADE,
    user_id    text NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    answer     text,                            -- NULL after the decision
    track_name text NOT NULL,
    declines   int  NOT NULL DEFAULT 0,
    status     text NOT NULL CHECK (status IN ('pending', 'declined')),
    updated_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (club_id, user_id)
);

ALTER TABLE roadmap_steps ADD COLUMN chapter_id text REFERENCES club_chapters (id) ON DELETE RESTRICT;
CREATE INDEX roadmap_steps_chapter ON roadmap_steps (chapter_id) WHERE chapter_id IS NOT NULL;

-- Books have up to 40 chapters. Roadmaps had a limit of 30 steps.
ALTER TABLE roadmap_steps DROP CONSTRAINT roadmap_steps_position_check;
ALTER TABLE roadmap_steps ADD CONSTRAINT roadmap_steps_position_check CHECK (position BETWEEN 1 AND 40);
```

- Approve: delete the request and add the member in one transaction.
- Each member track has its own `roadmap_steps` rows with `chapter_id`. Kukis use `posts.step_id` as before.
- Rename: update the chapter and all linked steps in one transaction.
- Leave or removal: delete the member row. Set `chapter_id = NULL` on the steps of the track.
- Go code checks "1 active read". The check uses the date of today.
- Add 4 kinds to the `notifications.kind` CHECK: `club_request`, `club_approved`, `club_removed`, `chapter_open`.
- The Down migration sets the 30 limit again only if no roadmap has more than 30 steps.

### 4.2 Go packages

```mermaid
flowchart LR
    web["adapter/web/clubs.go"] --> clubs["feature/clubs"]
    cron["adapter/cron"] --> clubs
    posts["feature/posts"] -->|"MayPost"| clubs
    clubs --> roadmaps["feature/roadmaps"]
    clubs --> tracks["feature/tracks"]
    clubs --> notifications["feature/notifications"]
    clubs --> media["feature/media"]
    clubs -.->|HTTP| OL["Open Library"]
```

| Package | Change |
|---|---|
| `clubs` (new) | `Start`, `Get`, `List`, `Chapter`, `Request`, `Approve`, `Decline`, `Leave`, `Remove`, `End`, `EditChapters`, `MayPost`, `OpenToday`, `Lookup`. Own `sqlc.yaml` entry. |
| `posts` | Calls `clubs.MayPost` on create and edit. |
| `roadmaps` | `Save`, `Delete`, `SetChecked` refuse a track with `chapter_id` steps. |
| `notifications` | 4 new kinds. |

`MayPost` answers one question: if the track is a club track, is the step an open chapter.

### 4.3 Web routes

| Route | Function |
|---|---|
| `GET /reads` | Reads page |
| `GET /reads/new`, `POST /reads` | Start a read |
| `GET /reads/new/isbn/{isbn}` | ISBN lookup (JSON for `book-lookup.js`). Under `/new` because `/reads/isbn/…` conflicts with `/reads/{slug}/join`. |
| `GET /reads/{slug}` | Club page and host tools |
| `GET /reads/{slug}/{n}` | Chapter page |
| `GET /reads/{slug}/join`, `POST /reads/{slug}/requests` | Ask to join |
| `POST /reads/{slug}/requests/{user}/approve`, `/decline` | Host decision |
| `POST /reads/{slug}/leave` | Leave |
| `GET`, `POST /reads/{slug}/members/{user}/remove` | Remove, with a confirm page |
| `POST /reads/{slug}/chapters` | Edit chapters |
| `GET`, `POST /reads/{slug}/end` | End early, with a confirm page |

`router.go` only adds the routes. `layout.templ` only adds the Reads nav item.

### 4.4 Daily cron

`POST /internal/cron/daily` calls `clubs.OpenToday`. It sends `chapter_open`. Two runs on one day give the same result.

### 4.5 Success measures

- Main measure: the percentage of members on probation at join who become full members before the read ends.
- Health: the percentage of members who post to half or more of the open chapters, requests to approvals, kukis for each chapter.
- Frontend PostHog events: `read_started`, `read_join_requested`, `read_joined`, `read_left`, `read_ended`. Add `club: true` to the post event.
- `read_ended` comes only from an early end (`early: true`). A read that ends on schedule has its end date in the database. `read_joined` has `probation`, for the main measure.

## 5. App and user flow

```mermaid
sequenceDiagram
    actor H as Host
    actor P as Person
    participant K as Kukijar
    participant OL as Open Library
    H->>K: Start a read (ISBN)
    K->>OL: Look up ISBN
    OL-->>K: Title, authors, cover
    H->>K: Chapters, pace, question
    K-->>H: Club page + host track
    P->>K: Join this read + answer
    K-->>H: Notification: ask to join
    H->>K: Approve
    K-->>P: Notification: approved + track
    Note over K: Daily cron
    K-->>P: Notification: chapter opens
    P->>K: Post kuki to chapter
    K-->>P: Kuki on track, chapter page, feeds
```

- A member on probation leaves it through the usual checks. The existing `probation_ended` notification tells them.

## 6. Tech stack

No new dependencies.

| Layer | Use |
|---|---|
| Go, `net/http` | Routes. Open Library call with a timeout. |
| templ, htmx | Pages, approve and decline |
| Postgres, pgx, sqlc, goose | Tables, one migration |
| S3 bucket, `media` | Covers |
| GitHub Actions `cron` | Chapter opens |
| Frontend PostHog | Events |
| Vanilla JS, plain CSS | Chapter rows, ISBN fill, drawn cover, dark mode |
| Open Library | Free book data |

## 7. Implementation plan

Make one PR for each phase. Use rebase merge. Phases 3 and 5 wait for designs.

```mermaid
flowchart LR
    P1["1 Clubs core"] --> P2["2 Join"] --> P3["3 Pages"]
    P2 --> P4["4 Daily job"]
    P3 --> P5["5 ISBN lookup"]
    P3 --> P6["6 Measures"]
```

| Phase | Content | Tests against Postgres |
|---|---|---|
| 1. Clubs core | Migration, `clubs` core, `MayPost` in `posts`, `roadmaps` lock | Host rules. Cap 30 or 50. Open dates for 7 and 14 days. No post to a closed chapter. No club kuki without a chapter. No roadmap edit on a club track. |
| 2. Join | Requests, approve, decline, leave, remove, end. 3 notifications. | No request after the last chapter opens. Late member gets open chapters. Full club. Pending is not a member. 7-day wait. Block after 2 declines. Leave gives own roadmap, kukis leave chapter page. Early end opens all chapters. |
| 3. Pages | Start a read, club page, join dialog, chapter page, composer, host tools, Reads page | Browser test: desktop, mobile, light, dark |
| 4. Daily job | `OpenToday` in the daily cron | Two runs send one notification |
| 5. ISBN lookup | `Lookup`, cover copy, ISBN field | Fake server: full match, no chapters, not found, timeout |
| 6. Measures | Frontend PostHog events | — |
