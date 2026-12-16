# RFC 0001: Roadmaps on tracks

- Status: Implemented
- Date: 2026-12-09
- Design: "Kukijar — app design" canvas (https://claude.ai/artifact/V1GvCuPLpXZ8NqWhcZ48Ff). Artboards: Roadmap, Roadmap-Reader, Roadmap-Empty, RoadmapEdit-New, RoadmapEdit, RoadmapEdit-Delete, M-RoadmapEdit-Step, Post-Step, Compose-Step, with mobile and dark versions.

## 1. Project overview

A roadmap is the plan of a track. It is a list of steps. Each step tells what to learn and what to read. The owner checks a step when it is done. The owner attaches kukis to steps. Readers see the plan, the progress and the kukis of each step.

```mermaid
flowchart LR
    T["Track"] --> R["Roadmap<br/>0 or 1"]
    R --> S1["Step 1 ✓"] & S2["Step 2 (current)"] & S3["Step 3"]
    S1 --> K1["Kukis"]
    S2 --> K2["Kukis"]
```

**Why:** Many people start a track with a plan. The plan is outside Kukijar, and readers cannot see it. A roadmap keeps the plan near the work.

**Out of scope:** A roadmap is not a course or a to-do app. It makes no notifications, feed items or badges.

| Word | Meaning |
|---|---|
| Roadmap | The plan of one track. A track has 0 or 1 roadmap. |
| Step | One item of a roadmap. It has a title and text. |
| Current step | The first step that is not checked |
| Faint step | A checked step with no kuki. It shows dim. |

## 2. Core requirements

### 2.1 Access and limits

| Item | Rule |
|---|---|
| Who changes a roadmap | Only the track owner, also on probation. No kuki is necessary first. |
| Who reads a roadmap | All users |
| Roadmaps for each track | 0 or 1 |
| Steps | 30 maximum |
| Step title | 1 to 80 characters, necessary |
| Step text | 0 to 2,000 visible characters. Link addresses do not count. |
| Counter | Shows "N left" from 150 characters. Save stops if a step is over the limit. |

### 2.2 Text format

| Pasted item | Result |
|---|---|
| Bold, italic, links | Kept |
| Lists | Kept, with one sub-level |
| Headings | Bold lines |
| Code, tables, quotes | Plain text |
| Images | Removed |

### 2.3 Kukis and steps

- A kuki has 0 or 1 step.
- The step and the kuki must be in the same track.
- The owner changes the step in Edit cookie.
- Each step has a fixed ID. Checks and kuki links stay with the step when the order changes.

### 2.4 Checks

```mermaid
stateDiagram-v2
    [*] --> Open
    Open --> Checked: owner checks
    Checked --> Open: owner removes check
    Checked --> Faint: no kuki on the step
    Faint --> Checked: kuki attached
```

- Only the owner checks a step, in any order.
- A check saves immediately.
- Checks and the track status do not change each other.

### 2.5 Delete

| Delete | Result |
|---|---|
| Step | Its kukis stay, with no step |
| Roadmap | All kukis stay |
| Track | The roadmap is deleted too |

Kukis keep their reactions and saves.

### 2.6 Visibility

- The roadmap shows only on the Roadmap tab of the track page.
- The kuki page shows one line: "Roadmap › {step title}".
- Feed cards, profile cards, RSS, share cards and Explore show no roadmap data.
- A check makes no notification and no feed item.
- The Roadmap tab uses the `noindex` rule of the track page.
- Links in step text use the kuki link sanitizer.
- Kukis under a step use the rules of the Kukis tab.

### 2.7 Platforms

Web only: desktop and mobile, light and dark. The API and the iOS app come later.

## 3. Core features

| Feature | Content |
|---|---|
| Roadmap tab, owner | Tabs Kukis and Roadmap. "{done} of {total} steps done" and a progress bar. Timeline with a checkbox, title and status line for each step. The current step is open. An open step shows its text, its kukis and **Post a kuki to this step**. Anchor `#step-{n}` opens a step. |
| Roadmap tab, reader | The same view, read-only. No tab if there is no roadmap. |
| No roadmap, owner | "Plan this track as steps" and **Create roadmap**. |
| Editor | Separate page. Each row: drag handle (also arrow keys), title, open, delete. Text box with Bold, Italic, Link, List. **Add step** at the end. A new roadmap starts with 2 empty steps. |
| Delete roadmap | Dialog "Delete this roadmap?" It tells that the kukis stay. |
| Delete step | Dialog "Delete this step?" The delete occurs on save. |
| Step picker, composer | Next to the track picker, only if the track has a roadmap. First option "No step". Checked steps start with "✓". |
| Step picker, Edit cookie | The same picker. Use it to attach old kukis one at a time. |
| Step line, kuki page | Under the track name. Links to `/@{handle}/{track}/roadmap#step-{n}`. No line if no step. |

Editor save:

```mermaid
flowchart TD
    A["Select Save"] --> B["Remove empty steps"]
    B --> C{"Step with text<br/>and no title?"}
    C -->|yes| E1["Show error"]
    C -->|no| D{"Version same?"}
    D -->|no| E2["'This roadmap changed elsewhere.<br/>Reload to see it.'"]
    D -->|yes| F["Save all steps<br/>in one transaction"]
```

If you leave with changes that are not saved, the browser asks you to confirm.

Default step in the composer:

| Start | Selected step |
|---|---|
| Normal compose | The current step. "No step" if all steps are checked. |
| **Post a kuki to this step** | That step |
| Draft | The draft step. The current step if the draft step is deleted. |

**Not in this release:** API and iOS app, bulk attach of old kukis, reader progress, roadmap copies, a link to track status, roadmap data on cards, RSS, share cards, Explore or search, notifications, due dates, estimates, sub-steps, change history.

## 4. Core components

### 4.1 Data model

One goose migration. It adds tables and columns. It does not change existing data.

```mermaid
erDiagram
    tracks ||--o| roadmaps : has
    roadmaps ||--|{ roadmap_steps : has
    roadmap_steps ||--o{ posts : "step_id"
```

```sql
CREATE TABLE roadmaps (
    track_id   text PRIMARY KEY REFERENCES tracks (id) ON DELETE CASCADE,
    version    int NOT NULL DEFAULT 1,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE roadmap_steps (
    id         text PRIMARY KEY, -- ULID
    track_id   text NOT NULL REFERENCES roadmaps (track_id) ON DELETE CASCADE,
    position   int NOT NULL CHECK (position BETWEEN 1 AND 30),
    title      text NOT NULL CHECK (length(title) BETWEEN 1 AND 80),
    body_md    text NOT NULL DEFAULT '',
    checked_at timestamptz, -- NULL = not checked
    UNIQUE (track_id, position) DEFERRABLE INITIALLY DEFERRED
);

ALTER TABLE posts ADD COLUMN step_id text REFERENCES roadmap_steps (id) ON DELETE SET NULL;
CREATE INDEX posts_step ON posts (step_id) WHERE step_id IS NOT NULL;

ALTER TABLE roadmaps ENABLE ROW LEVEL SECURITY;
ALTER TABLE roadmap_steps ENABLE ROW LEVEL SECURITY;
```

- Drafts keep `step_id` in their JSON content.
- Go code checks that the step and the kuki are in the same track.
- The system calculates the current step. It does not store it.
- Kuki soft delete is not in the schema yet. Its PR must add the deleted-kuki filter to the step queries.

### 4.2 Go packages

| Package | Change |
|---|---|
| `roadmaps` (new) | Layout of `tracks`. `Get` (roadmap, steps, kuki count for each step). `Save` (replaces steps in one transaction, `ErrConflict` on an old version). `Delete`, `SetChecked`, `Steps`. |
| `posts` | Writes `step_id` on create and edit |
| `drafts` | Keeps `step_id` |
| Step text | goldmark and bluemonday. Tags: `strong`, `em`, `a`, `ul`, `ol`, `li`, `p`, `br`. |

### 4.3 Web routes

| Route | Function |
|---|---|
| `GET /@{handle}/{track}/roadmap` | Roadmap tab |
| `POST /tracks/{id}/roadmap/steps/{step}/check` | Check or uncheck a step |
| `GET`, `POST /tracks/{id}/roadmap/edit` | Editor, save |
| `GET`, `POST /tracks/{id}/roadmap/delete` | Delete page (no JS), delete |
| `GET /write/steps?track={id}` | Step picker for another track (htmx) |
| `GET /write?track={id}&step={step}` | Composer with a step selected |

- templ components: `RoadmapTab`, `RoadmapSteps`, `RoadmapEmpty`, `RoadmapForm`, `StepPicker`, `StepLine`.
- `roadmap-edit.js`: drag and arrow-key order, paste cleanup, counters, dialogs, warning for changes that are not saved.
- Without JS, up and down buttons and a plain text area do the same work.

## 5. App and user flow

```mermaid
flowchart TD
    subgraph Owner
        O1["Open track, Roadmap tab"] --> O2["Create roadmap"]
        O2 --> O3["Type step titles, paste text"]
        O3 --> O4["Save. Step 1 is current."]
        O4 --> O5["Post a kuki to the step"]
        O5 --> O6["Check the step.<br/>Next step is current."]
        O6 --> O5
    end
    subgraph Reader
        R1["Open track"] --> R2{"Roadmap?"}
        R2 -->|yes| R3["Roadmap tab: plan and kukis"]
        R4["Kuki page"] -->|"Roadmap › step"| R3
    end
```

Owner corrections:

| Problem | Action |
|---|---|
| Wrong step on a kuki | Edit cookie |
| The plan changes | Edit roadmap |
| The plan stops | Delete the roadmap. The kukis stay. |

## 6. Tech stack

No new dependencies.

| Layer | Use |
|---|---|
| Go, `net/http` | New routes |
| templ | Pages and components |
| htmx | Check a step without a reload |
| Postgres, pgx, sqlc, goose | Tables, one migration |
| goldmark, bluemonday | Step text |
| Vanilla JS | Editor tasks |
| Plain CSS | Timeline, faint steps, dark mode |

## 7. Implementation plan

Make one PR for each phase. Use rebase merge.

```mermaid
flowchart LR
    P1["1 Schema + service"] --> P2["2 Read-only tab"] --> P3["3 Editor"] --> P4["4 Checks"] --> P5["5 Kukis on steps"] --> P6["6 Docs + tests"]
```

| Phase | Content | Tests |
|---|---|---|
| 1. Schema and service | Migration, `roadmaps` package | Reorder keeps IDs, checks and kuki links. Old version gives a conflict. Limits. Only the owner writes. Delete keeps kukis. |
| 2. Read-only tab | Tabs, owner and reader views, empty state, anchors | — |
| 3. Editor | Form without JS, then `roadmap-edit.js` and delete dialogs | — |
| 4. Checks | htmx check request | — |
| 5. Kukis on steps | `posts.step_id`, pickers, draft step, kuki page line | — |
| 6. Docs and tests | Set this RFC to Implemented. It is the feature doc. | Accessibility. Browser: desktop, mobile, light, dark. |
