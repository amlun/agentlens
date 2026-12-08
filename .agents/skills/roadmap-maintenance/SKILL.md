---
name: roadmap-maintenance
description: Maintain AgentLens planning documents while implementing the Turn-level review roadmap.
---

# Roadmap maintenance

Use this skill when implementing, reviewing, or planning work covered by `docs/evolution-roadmap.md` or `docs/TODO.md`. Keep the product boundary centered on the existing session view: one Turn is one task, and no new top-level navigation is added without an explicit product decision.

## Required workflow

1. Read the relevant roadmap section and TODO items before changing code.
2. Tie each implementation change to a concrete TODO item. If work reveals new scope, add it to `docs/TODO.md` before implementing it.
3. In the same change that completes a task, update its checkbox and keep neighboring items accurate. Do not mark work complete based only on an intention, partial implementation, or unverified build.
4. Update `docs/evolution-roadmap.md` when a decision, phase boundary, acceptance criterion, or non-goal changes.
5. Distinguish observed facts, rule judgments, parsing degradation, and unknown results. Never infer success from missing tool output.
6. For UI work, check the existing session view at narrow widths, with keyboard navigation, long timelines, and live updates.

## Completion evidence

Before marking a TODO item complete, record the relevant tests or checks in the change summary. Use sanitized fixtures only. If validation is blocked, leave the item unchecked and note the blocker beside it.
