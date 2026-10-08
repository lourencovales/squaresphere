#!/usr/bin/env python3
"""Render docs/blueprint.json -> docs/BLUEPRINT.md.

docs/blueprint.json is the plan of record. BLUEPRINT.md is a read-only
rendering: never edit it by hand. Work status lives in the issue tickets
under .scratch/, not here.
"""

import json
from pathlib import Path

ROOT = Path(__file__).resolve().parent.parent
SRC = ROOT / "docs" / "blueprint.json"
OUT = ROOT / "docs" / "BLUEPRINT.md"


def render_gate(gate):
    if isinstance(gate, str):
        return f"- {gate}"
    desc = gate.get("description", "")
    cmd = gate.get("command")
    if cmd:
        return f"- {desc}\n  ```sh\n  {cmd}\n  ```"
    return f"- {desc}"


def render_task(task):
    deps = task.get("dependencies") or []
    dep_line = ", ".join(deps) if deps else "none"
    lines = [
        f"### {task['id']} {task['title']}",
        "",
        f"**Depends on:** {dep_line}",
        "",
        task.get("description", "").strip(),
        "",
    ]
    ac = task.get("acceptance_criteria") or []
    if ac:
        lines.append("**Acceptance criteria:**")
        lines.append("")
        lines.extend(f"- {c}" for c in ac)
        lines.append("")
    files = task.get("file_targets") or []
    if files:
        lines.append(f"**File targets:** {', '.join(f'`{f}`' for f in files)}")
        lines.append("")
    return "\n".join(lines)


def main():
    data = json.loads(SRC.read_text())
    out = [
        "# Blueprint",
        "",
        "> **Generated file — do not edit by hand.** The plan of record is "
        "`docs/blueprint.json`; this file is rendered from it by "
        "`scripts/render-blueprint.py`. Work status lives in the issue tickets "
        "under `.scratch/`.",
        "",
        "## Objective",
        "",
        data["objective"].strip(),
        "",
        "---",
        "",
    ]
    for phase in data["phases"]:
        out.append(f"## Phase {phase['id']}: {phase['title']}")
        out.append("")
        out.append(phase.get("description", "").strip())
        out.append("")
        out.append("### Tasks")
        out.append("")
        for task in phase.get("tasks", []):
            out.append(render_task(task))
        gates = phase.get("verification_gates") or []
        if gates:
            out.append("### Verification Gates")
            out.append("")
            out.extend(render_gate(g) for g in gates)
            out.append("")
        out.append("---")
        out.append("")
    OUT.write_text("\n".join(out).rstrip() + "\n")
    print(f"wrote {OUT.relative_to(ROOT)}")


if __name__ == "__main__":
    main()
