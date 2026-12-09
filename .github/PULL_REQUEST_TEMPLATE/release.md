<!--
Release PR: release/{version} into main, squash merged. Open it with ?template=release.md.
One table per area. Every change is one row with its issue. No long bullet lists and no bare list of Closes lines.
Add the row when the change lands on the release branch. Delete empty areas.
-->

# Levelrail X.Y.Z

<!-- One line: what this release is about. -->

## <Area, for example Sleep, Databases, Operations>

| What you get | Issue |
|---|---|
| <!-- The user-visible outcome in plain words --> | Closes #0000 |

## Upgrade notes

<!-- What an operator sees differently after upgrading. -->

- 

---

Squash of the release branch. Each user-visible change is listed below so the release notes keep it.

<!-- One block per user-visible commit. -->

BEGIN_NESTED_COMMIT
type(scope): user-visible outcome
END_NESTED_COMMIT

Release-As: X.Y.Z
