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
