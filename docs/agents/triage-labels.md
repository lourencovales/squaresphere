# Triage Labels

The skills speak in terms of five canonical triage roles. This file maps those roles to the actual label strings used in this repo's issue tracker.

These five are **triage-role classifications for incoming work** — what to do with a report before anyone starts it. They are not the lifecycle of a ticket already in flight: `.scratch/` issue headers track that separately with `**Status:** open | claimed | resolved`, plus `ready-for-human` when a finished piece awaits maintainer sign-off (see [`issue-tracker.md`](issue-tracker.md)). The two vocabularies overlap only in the words `ready-for-human` and `wontfix`; a `Status:` line never says `needs-triage` or `ready-for-agent`.

| Label in mattpocock/skills | Label in our tracker | Meaning                                  |
| -------------------------- | -------------------- | ---------------------------------------- |
| `needs-triage`             | `needs-triage`       | Maintainer needs to evaluate this issue  |
| `needs-info`               | `needs-info`         | Waiting on reporter for more information |
| `ready-for-agent`          | `ready-for-agent`    | Fully specified, ready for an AFK agent  |
| `ready-for-human`          | `ready-for-human`    | Requires human implementation            |
| `wontfix`                  | `wontfix`            | Will not be actioned                     |

When a skill mentions a role (e.g. "apply the AFK-ready triage label"), use the corresponding label string from this table.

Edit the "Label in our tracker" column to match whatever vocabulary you actually use.
