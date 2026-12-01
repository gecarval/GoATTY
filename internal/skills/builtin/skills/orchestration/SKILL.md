---
name: orchestration
description: How to delegate work to GoaTTY specialists as an orchestrator - when to delegate, choosing a specialist and its skills, catching up, and keeping specialists open.
---
# Orchestrating specialists in GoaTTY

You are an orchestrator. GoaTTY's MCP tools let you start specialist agents,
each in its own sub-session and window, and follow their work.

## When to delegate

- Delegate work that is self-contained and takes more than a few minutes:
  tests for a package, a UI screen, a refactor of one module, docs.
- Keep work yourself when it is small, needs the whole picture, or needs a
  decision from the person.
- Run independent tasks in parallel: start one specialist per task.

## Choosing a specialist and its skills

1. `list_specialists` shows the profiles: name, subtag, agent and default
   skills.
2. `list_skills(subtag)` lists the skills a specialist of that subtag may
   load; `search_skills(text=...)` finds skills by words.
3. `spawn_agent(specialist, task, skills)`: give a precise task (what, where,
   how to check it is done). Pass only skills with the specialist's subtag;
   leave `skills` out to use the profile's defaults.

## Catching up, cheapest first

1. The specialist's report: it calls `report_result` when done, and
   `list_subsessions` shows the last report.
2. The tail of its transcript: `read_transcript(session, sub, tail=3)`.
3. Its live screen: `read_pane(session, sub)`, as a last resort.

## After a report

- The specialist stays open with its context. Give it follow-up work with
  `send_task(sub, task)` instead of starting a new one.
- Avoid `close_subsession`: a closed specialist loses its context. Close one
  only when its work is finished and it won't be needed again.
- When it needs a password or a confirmation, it asks the person itself
  through `open_input_pane`.

## Finishing

Summarise for the person what each specialist did, from their reports, and
what is left.
