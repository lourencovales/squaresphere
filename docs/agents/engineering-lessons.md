# Engineering lessons

Twelve checks. Read this before you implement a ticket that cites a measurement,
write a gate, or record a claim. The incidents behind them are in git history and
in two records: [`.scratch/webmail-v1.10/record.md`](../../.scratch/webmail-v1.10/record.md)
for the geometry and gate work, and the v1.9/v1.11 records for the review passes
that produced them.

## Checks

1. **Re-derive a ticket's numbers against the render.** Re-derive each number
   against the render or the cascade before building to it; if it does not add up,
   stop and report. A ticket's number is a hypothesis — five asked for a result
   their own stated mechanism could not produce.

2. **Treat an audit as a hypothesis set, not a fact set.** Name the evidence type
   behind every claim (source read vs measurement) and have the reviewer attack it
   rather than confirm it; six of ten "confirmed" desktop claims did not survive
   pixels.

3. **Every primitive gets a positive gate.** Assert what a surface *must* do, and
   see each new assertion fail before it counts. Negative assertions leave every
   surface free to omit the grammar and stay green.

4. **Ask what the fix hides.** After fixing X, ask "can X still happen through this
   fix?" and "what does this fix hide, delete or stop measuring?". A fix can
   contain the defect it removes, or a worse one it does not name.

5. **Measure the axis you changed and the one you did not.** State which axis the
   fix touches, then measure and report both; a fix can double the vertical rhythm
   while nothing horizontal shows it.

6. **Every green claim carries the command and its exit code.** A reviewer's
   verdict is judgement and reviewers have no shell, so only a run is proof.

7. **Check what the environment did to the evidence.** A measurement taken through
   a broken environment is not evidence and reads exactly like a defect; the traps
   are in `docs/dev-environment.md` — verify a mailbox over IMAP and never read a
   zero-row `/mail` as an empty inbox.

8. **Supersede records; never rewrite them.** Append a dated correction and leave
   the earlier belief standing, because editing it in place destroys the only
   account of how the error survived; take dates from the clock, not memory.

9. **An exemption is a hole with a reason nothing re-reads.** Give every exemption
   a printed argument, and re-read it whenever the surface moves; gates rot at
   their exemptions.

10. **One source of truth per fact.** Every other copy points at it rather than
    restating it — a duplicated enumeration rots in the copy nobody tests.

11. **State the limits of your own evidence.** End every artifact with what it did
    not measure and how it was verified instead.

12. **Partition by angle and close on the raised findings.** Give each reviewer one
    angle (server vs client, handler vs CSS) and a read budget, then review only
    what it raised; an unbounded review times out with no verdict.
