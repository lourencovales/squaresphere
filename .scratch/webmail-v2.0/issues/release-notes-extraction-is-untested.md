# 04: The release-notes extraction has a guard and has never been run

**Status:** resolved
**Type:** task
**Blocked by:** none

**Severity: low.** This was inherited as "the release workflow would publish an
empty release if a tag precedes its CHANGELOG section". **It would not** — the
guard already exists. What is missing is a test of the extraction, and two small
defects in it. Filed so they are found in a test rather than during a release.

## Symptom

`.gitea/workflows/release.yaml` extracts the release body from `CHANGELOG.md`
with an `awk` one-liner and then requires the result. Neither the extraction nor
the guard has ever run under a tag push in this tree, and the extraction has two
narrow defects that a test would catch and a release would not.

## Evidence

The two steps, quoted from `.gitea/workflows/release.yaml`:

```yaml
      - name: extract release notes from CHANGELOG
        run: |
          awk "/^## \[${RELEASE_TAG}\]/{found=1; next} \
               /^## \[v[0-9]/{if(found) exit} found" \
              CHANGELOG.md > release_notes.txt
      - name: require release notes
        run: test -s release_notes.txt
```

So an absent section produces an empty `release_notes.txt`, `test -s` fails the
step, and the job stops before `create release`: **the release fails rather than
publishing empty notes.** The workflow's own dry-run comment says the same
("tagging HEAD without the commit leaves the tagged tree without the section, so
`require release notes` fails"). `CHANGELOG.md:7` carries `## [v2.0] - unreleased`,
so the v2.0 extraction is non-empty at HEAD. `git tag` shows v1.8, v1.9 and v1.10
deliberately untagged (the newest tag is `v1.11`), so a v2.0 tag is the first
release this path will serve.

Residual defects, both in the extraction step:

1. **The tag is interpolated unquoted into the awk program.** `awk
   "/^## \[${RELEASE_TAG}\]/…"` lets the shell paste the tag into a regex
   unescaped, so `v2.0` matches `v2x0` as well as `v2.0`, and any regex
   metacharacter a tag may carry changes what matches. In practice the tag set
   is controlled by the maintainer and `validate tag name` restricts it to
   `[A-Za-z0-9._-]`, so it is imprecision rather than an exploit — but it means
   the extraction can match a section that is not the tag. Fix: pass the tag as
   data (`awk -v tag="$RELEASE_TAG"` and compare with `substr($0, 1, length(prefix)) == prefix`,
   or escape the value), and match the heading literally.
2. **The section ends only at a heading matching `^## \[v[0-9]`.** A following
   heading of another form — `## [Unreleased]`, `## [next]` — is swallowed into
   the body, so the release notes would carry the next section's prose under this
   version's title. Fix: end at any `## [` heading, or at `^## ` generally.

## Done means

The extraction becomes a tested script rather than a step-line in YAML: the awk
invocation moves into `scripts/` (a `release-notes.sh` taking the tag as an
argument), and a Go test in the root module table-drives it over a fixture
CHANGELOG — asserting non-empty notes for a present section, failure (non-zero
exit) for an absent one, a literal tag match (`v1.2` does not match `v1x2`), and
that an `## [Unreleased]` heading after the tagged section is not included. The
workflow then calls the script. A recorded dry run (`v0.0.0-dryrun`, per the
workflow comment) also closes it, but a script with a test beats a procedure in a
comment.

## Comments

Filed from the documentation sweep. The original framing came from a line in
`docs/agents/engineering-lessons.md` that pass 2 deleted before this ticket
existed; it had asserted the empty-release hazard after the guard was added, and a
`keep-caveat` is only as good as the day the caveat was last true.
