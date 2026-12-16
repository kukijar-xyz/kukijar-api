# RFC 0002: Trust that moves

- Status: Implemented
- Date: 2026-12-11

## 1. Project overview

Trust is the quiet reputation of a member. It is a number from 0.3 to 2.0. It sets the weight of each reaction the member gives.

Today trust never changes. Every member has 1.0. The rules page tells members that trust goes up and down. That is not true yet. This RFC makes it true.

**Why:** Members who post well over time must have more weight. Members whose kukis fold must have less weight for some time.

**Limits:**
- Trust is not a score. No one sees the number. A member sees only their own level.
- Trust does not show in the feed, on profiles of other people, or in counts.
- Moderators, suspensions and reports are not in this release.

| Word | Meaning |
|---|---|
| Trust | A number from 0.3 to 2.0. Each member starts at 1.0. |
| Level | 🌧️ Rebuilding (less than 0.8), 🌤️ Steady (0.8 to less than 1.5), ☀️ Trusted (1.5 or more). |
| Weight | The trust of a member at the time they reacted. It is saved with the reaction. |
| Counting member | A member whose reactions and saves can raise the trust of an author. See 2.3. |
| Gain | An increase of trust. Gains do not expire. |
| Penalty | A decrease of trust. Penalties expire after 90 days. |
| Refund | A penalty that comes back. A refund is not a gain. |
| Week end | Sunday 24:00 UTC. All trust changes happen at week end. |

## 2. Core requirements

### 2.1 Range and levels

- Trust is from 0.3 to 2.0.
- Every member starts at 1.0.
- Levels:

```mermaid
flowchart LR
    R["🌧️ Rebuilding<br/>0.3 to less than 0.8"] --- S["🌤️ Steady<br/>0.8 to less than 1.5"] --- T["☀️ Trusted<br/>1.5 to 2.0"]
```

### 2.2 Gains

All gains are checked at week end.

| Gain | Amount | When |
|---|---|---|
| Weekly | +0.02 | You posted 1 or more kukis this week. No kuki from this week is folded at week end. More kukis in the same week add nothing. |
| Kuki | +0.03 | A kuki has 3 or more counting members. Each counting member gave a good reaction (🍪 💡 🔥 👀 🧠) or saved it. |
| Saves | +0.02 | 2 or more of the counting members of a kuki saved it. |

- A kuki of any age can earn the kuki gain and the saves gain.
- Each kuki earns each gain one time only.
- The saves gain can come in a later week than the kuki gain.
- A folded kuki earns no gain. It can earn the gain after it unfolds.
- Slop is not a good reaction.

### 2.3 Counting members

A member counts for an author when all of these are true:

1. The member is past probation and can post.
2. The trust of the member is 0.8 or more.
3. The member is not the inviter of the author while the author is on probation. After probation, the inviter counts.
4. The member counted for 2 or fewer kuki gains of this author in the last 30 days. So one member helps with a maximum of 3 kukis of one author in 30 days.

- A member who reacts and also saves counts as 1 member.
- An author cannot react to their own kukis. So the author never counts.
- These rules are for gains only. The probation rules do not change.

### 2.4 Limits on gains

Apply the limits in this order:

```mermaid
flowchart TD
    A["Add all gains of the week"] --> B{"More than 0.05?"}
    B -- Yes --> C["Use 0.05. The rest is lost."]
    B -- No --> D["Use the sum"]
    C --> E{"Trust 1.5 or more<br/>before the gain?"}
    D --> E
    E -- Yes --> F["Cut the gain in half"]
    E -- No --> G["Use the full gain"]
    F --> H{"On probation?"}
    G --> H
    H -- Yes --> I["Trust stops at 1.2"]
    H -- No --> J["Trust stops at 2.0"]
```

- Maximum gain: 0.05 each week.
- Above 1.5: look at trust before the gain. If it is 1.5 or more, cut the full gain in half.
- On probation: trust stops at 1.2.
- Trust never goes above 2.0.
- Refunds do not use the weekly limit. They are not cut in half.

**Pace:** at the maximum gain each week, 1.0 to 1.5 takes about 2½ months. 1.5 to 2.0 takes about 5 more months.

### 2.5 Penalties

| Penalty | Amount | Comes back |
|---|---|---|
| Fold | −0.15 for each folded kuki | When the kuki unfolds, or 90 days after the penalty. The first of the two. |
| Break | −0.02 each week after 60 days without a kuki | Never. Post to earn it back. |

**Fold:**
- The fold check runs at week end. If a kuki folds and unfolds in the same week, nothing happens.
- Each fold is a new penalty. Three folds cost 0.45.
- A kuki that stays folded costs trust one time only. If its penalty expires while it is still folded, it costs nothing more. It can cost trust again only after a week end sees it unfolded and it then folds again.
- If you delete a folded kuki, the penalty does not come back early. It comes back after 90 days.
- Trust never goes below 0.3. If the floor stops part of a penalty, only the real loss comes back.
- A refund never takes trust above 2.0.

**Break:**
- It starts when your last kuki is more than 60 days old. Drafts and reactions do not count.
- It stops when you post a kuki.
- It never takes trust below 1.0. If your trust is 1.0 or less, nothing happens.

### 2.6 Things that do not change trust

- One Slop vote.
- Few reactions.
- Unfollows.
- A paused track.
- Deleting your own kuki, if it is not folded.
- Voting Slop. A Slop vote never costs the voter trust. Misuse of Slop is a manual task for later.

### 2.7 Fold rule

The fold rule gets one new condition. A kuki folds when all three are true:

1. **W ≥ 3.** W is the total weight of all reactions on the kuki.
2. **S > W ÷ 2.** S is the total weight of Slop reactions.
3. **P ≥ 2.** P is the number of different people who voted Slop. **This condition is new.**

So one member can never fold a kuki alone, whatever their trust.

| Reactions (trust) | W | S | P | Folds? |
|---|---|---|---|---|
| Anna (2.0) Slop, Ben (1.0) Sweet | 3.0 | 2.0 | 1 | No. Only 1 person voted Slop. |
| Anna (2.0) Slop, Cem (2.0) Slop | 4.0 | 4.0 | 2 | Yes |
| Anna (2.0) Slop, Ben (1.0) Slop, 4 people (1.0) Sweet | 7.0 | 3.0 | 2 | No. 3.0 is not more than 3.5. |

Today every weight is 1.0. Conditions 1 and 2 already need 2 Slop votes. No kuki folds or unfolds because of this change.

### 2.8 Reaction weight

- The weight of a reaction is the trust of the member when they reacted.
- The weight does not change later. This is the same as today.
- The weight is used in two places: the fold rule and the "Mostly …" line.

### 2.9 Launch

- Every member starts at 1.0.
- Only weeks after launch count.
- Kukis that are folded at launch do not cost trust.
- Old kukis can earn the kuki gain from their reactions and saves. The weekly limit stops a big jump.

### 2.10 Visibility

- A member sees only their own level. No one sees the number.
- When the level of a member changes, they get a notification.
- No notification for a change inside the same level.

### 2.11 Platforms

- Web: profile, notifications, rules page.
- iOS app: the `/api/v1/me` standing already shows the level. The new notification kind goes into the API.

## 3. Core features

### 3.1 Weekly trust update

A job runs at week end. It changes the trust of each member. See 4.3 for the steps.

### 3.2 Level change notification

The member gets one notification when their level changes. It says what changed in bold, then why and what it means.

| Change | Text |
|---|---|
| Up to ☀️ Trusted | "**You're now ☀️ Trusted.** Steady posting, good reactions and saves raised your trust. Your reactions now count for more." |
| Up to 🌤️ Steady | "**You're back to 🌤️ Steady.** Your trust recovered. Your reactions count fully again." |
| Down to 🌤️ Steady | "**You're now 🌤️ Steady.** A folded kuki or a long break lowered your trust. Your reactions still count fully. Only you can see your level." |
| Down to 🌧️ Rebuilding | "**You're now 🌧️ Rebuilding.** Folded kukis lowered your trust, so your reactions count for less for now. Steady posting brings it back. Only you can see your level." |

- Only folds can lower trust below 🌤️ Steady, because a break stops at 1.0. That is why the Rebuilding text names folds alone.
- The notification has no actor, no kuki and no number.
- It always shows. There is no switch to turn it off. This is the same as for probation notices.

### 3.3 Profile level

No change to the layout. The tooltip text changes:

> Trust: {level}, level {n} of 3. It goes up with steady posting, good reactions and saves. It goes down when your kukis fold.

### 3.4 Rules page

Change these sections in `pages.templ`:

**Trust**
> Your quiet reputation. Everyone starts at 🌤️ Steady.
> - ⬆️ Post each week, and get good reactions and saves from many people
> - ⬇️ A fold costs trust. It comes back when the kuki unfolds, or after 90 days
> - 💤 After 60 days without a kuki, trust drifts back toward 🌤️ Steady
> - 👁️ Only you can see your level

**Folding**
> When **over half** the reaction weight is Slop, from **at least 2 people** and at least **3 people's worth**, the kuki folds.

### 3.5 Fold note on the kuki page

`post.templ` says: "A fold lowers your trust a little; steady posting brings it back."

New text: "A fold lowers your trust a little. It comes back when the kuki unfolds, or after 90 days."

### Not in this release

- Moderators: remove a kuki, suspend a member.
- Penalty for an invited member who is suspended.
- Penalty for Slop misuse. Reports are manual.
- Trust history for the member.
- The trust number in any screen.
- Invite grants from trust.

## 4. Core components

### 4.1 Data model

One new goose migration. It adds a table and a column. It does not change existing trust values.

```sql
CREATE TABLE trust_events (
    id          text PRIMARY KEY, -- ULID
    user_id     uuid NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    kind        text NOT NULL CHECK (kind IN ('week', 'kuki', 'saves', 'fold', 'break')),
    week        date NOT NULL,    -- the Monday that starts the week
    post_id     text,             -- no FK: the event stays when the kuki is deleted
    amount      real NOT NULL,    -- the change that was applied, after limits and the floor
    counted_by  uuid[] NOT NULL DEFAULT '{}', -- kuki gains: the counting members
    ends_at     timestamptz,      -- fold: when the penalty expires
    refunded_at timestamptz,      -- fold: when it came back
    closed_at   timestamptz,      -- fold: when a run saw the kuki unfolded; until then it can't be charged again
    created_at  timestamptz NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX trust_events_weekly ON trust_events (user_id, kind, week) WHERE kind IN ('week', 'break');
CREATE UNIQUE INDEX trust_events_kuki ON trust_events (kind, post_id) WHERE kind IN ('kuki', 'saves');
CREATE UNIQUE INDEX trust_events_open_fold ON trust_events (post_id) WHERE kind = 'fold' AND closed_at IS NULL;
CREATE INDEX trust_events_user_created ON trust_events (user_id, created_at);
ALTER TABLE trust_events ENABLE ROW LEVEL SECURITY;

ALTER TABLE users ADD COLUMN trust_week date; -- the last week the job finished for this member

-- Start fresh: kukis folded now cost nothing. An open fold of 0 stops a penalty, and unfold refunds 0.
INSERT INTO trust_events (id, user_id, kind, week, post_id, amount, ends_at)
SELECT gen_random_uuid()::text, author_id, 'fold', date_trunc('week', now())::date, id, 0, now() + interval '90 days'
FROM posts WHERE folded;

UPDATE users SET trust_week = date_trunc('week', now())::date - 7;

-- New notification kind.
ALTER TABLE notifications DROP CONSTRAINT notifications_kind_check;
ALTER TABLE notifications ADD CONSTRAINT notifications_kind_check CHECK (kind IN
    ('reaction', 'follow', 'new_track', 'invite_accepted', 'slop', 'folded', 'probation_ended', 'trust_level'));
```

- `users.trust` stays the one source of the trust value. `trust_events` is the record of each change.
- The unique indexes stop a gain or a penalty from happening two times.
- `counted_by` lets the job apply the rule "a maximum of 3 kukis in 30 days" (2.3, item 4).
- The Down migration drops the table, the column and the new notification kind. It does not reset trust.

### 4.2 Go packages

- New package `internal/feature/trust`. It uses the same layout as other features: `service.go`, `queries.sql`, tests against Postgres. Add it to `sqlc.yaml`.
  - `RunWeek(ctx) (int, error)`: does the weekly update for each member who is not done. Returns the number of members done.
  - One transaction for each member. If the job stops, the next run continues.
- `users.TrustLevel` stays where it is. The trust package uses it to find a level change.
- `reactions`: the `Weights` query also returns the number of people for each kind. `refold` adds the condition P ≥ 2.
- `notifications`: new kind `TrustLevel = "trust_level"`, with the level in `data`.
- `cron`: `web/router.go` adds a `Job{Name: "update trust", Run: d.Trust.RunWeek}` to its job list. `cmd/web` builds the service. Remove the comment "Trust update … are added with their features" from `cron.go`.

### 4.3 Weekly job

The cron already runs each hour. The job does work only for members whose `trust_week` is older than the last full week. So it runs one time each week for each member.

```mermaid
flowchart TD
    Start["Hourly cron"] --> Q{"Members with trust_week<br/>before the last full week?"}
    Q -- No --> Stop["Do nothing"]
    Q -- Yes --> M["For each member, in one transaction"]
    M --> F1["1. Folds: penalty −0.15 for each new folded kuki"]
    F1 --> F2["2. Refunds: unfolded kukis, and penalties older than 90 days"]
    F2 --> G1["3. Gains: weekly, kuki, saves"]
    G1 --> G2["4. Limits: 0.05, half above 1.5, 1.2 on probation, 2.0"]
    G2 --> B["5. Break: −0.02 if last kuki is more than 60 days old, not below 1.0"]
    B --> L{"6. Level changed?"}
    L -- Yes --> N["Send notification"]
    L -- No --> W["Set trust_week"]
    N --> W
```

- The floor 0.3 applies at each penalty. The event saves the real loss.
- Step 1 does not add a penalty to a kuki that has an open fold event (`closed_at` is empty). Step 2 closes the fold events of kukis that are unfolded now.
- Step 2 does not refund a deleted kuki early. It refunds it when `ends_at` comes.
- Step 3 records the counting members of each kuki gain in `counted_by`.
- The gains of one week share the 0.05 limit in the order weekly, kuki, saves. A gain that gets 0 after the limit is still recorded with amount 0. So the kuki cannot earn it again.

### 4.4 Web and API

| Place | Change |
|---|---|
| `templates/pages.templ` | Rules page text (3.4) |
| `templates/post.templ` | Fold note (3.5) |
| `templates/profile.templ` | Tooltip text (3.3) |
| `templates/notifications.templ` | Show `trust_level` |
| `api/notifications.go`, `api/openapi.yaml` | Add the `trust_level` kind |

No new routes.

## 5. App and user flow

**A member who posts well**

```mermaid
sequenceDiagram
    participant M as Member
    participant R as Readers
    participant J as Weekly job
    M->>R: Posts a kuki this week
    R->>M: 3 counting members react, 2 save
    J->>M: Week end: +0.02 week, +0.03 kuki, +0.02 saves
    Note over J: Sum 0.07. The limit makes it 0.05.
    J-->>M: After about 10 good weeks: "You're now ☀️ Trusted"
```

**A member whose kukis fold**

| Day | Event | Trust | Level |
|---|---|---|---|
| 0 | Start | 1.20 | 🌤️ Steady |
| 1 | Kuki A folds | 1.05 (week end) | 🌤️ Steady |
| 5 | Kuki B folds | 0.90 (week end) | 🌤️ Steady |
| 10 | Kuki C folds | 0.75 (week end) | 🌧️ Rebuilding. Notification. |
| 30 | Kuki B unfolds | 0.90 (week end) | 🌤️ Steady. Notification. |
| about 91 | A expires | 1.05, plus gains | 🌤️ Steady |
| about 100 | C expires | 1.20, plus gains | 🌤️ Steady |

**A member who stops posting**
1. Trust is 1.6. The last kuki was 60 days ago.
2. Each week end, trust goes down 0.02.
3. At 1.48 the level changes to 🌤️ Steady. Notification.
4. The member posts a kuki. The drift stops.

## 6. Tech stack

No new dependencies.

| Layer | Use |
|---|---|
| Go | The `trust` feature package and the weekly job |
| Postgres, pgx, sqlc, goose | One table, one column, one migration |
| templ | Text changes and the new notification |
| GitHub Actions `cron` workflow | Already runs each hour. No change. |

## 7. Implementation plan

Make one PR for each phase. Use rebase merge.

**Phase 1: Fold rule** (`fix(reactions)`)
- `Weights` returns the number of people for each kind.
- `refold` adds P ≥ 2.
- Rules page Folding text (3.4).
- Tests: one member with trust 2.0 cannot fold a kuki alone. Two members can.

**Phase 2: Trust engine** (`feat(trust)`)
- Migration (4.1).
- Package `internal/feature/trust` and `RunWeek` (4.3).
- Cron job in `cmd/web`.
- Tests against Postgres:
  - weekly gain, and no gain when a kuki of the week is folded
  - kuki gain at 3 counting members, saves gain at 2 saves, one time only
  - counting members: probation, trust below 0.8, inviter during probation, the 3-kukis rule
  - the 0.05 limit, half above 1.5, 1.2 on probation, 2.0 maximum
  - fold penalty, refund on unfold, refund after 90 days, no early refund after delete, floor 0.3
  - break after 60 days, not below 1.0, stops after a post
  - the job is safe to run two times in the same week
  - kukis folded at launch cost nothing

**Phase 3: What the member sees** (`feat(trust)`)
- `trust_level` notification on web and in the API, with `openapi.yaml`.
- Rules page Trust text, fold note and profile tooltip (3.3 to 3.5).
- Test: a level change sends one notification. A change inside a level sends none.
