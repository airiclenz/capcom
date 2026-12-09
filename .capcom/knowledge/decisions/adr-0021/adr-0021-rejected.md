---
title: "ADR 0021 rejected options: moving whole subtrees, a config.yaml opt-in key, a check that only reports misplaced issues"
labels: [background]
---

- **Moving a closed issue with its whole subtree.** Every children directory would stay beside its
  node file in one root, and ADR 0001 would stand unamended. But a closed child of an open Parent,
  the common case of a finished step in running work, would stay in `issues/`, so the open tree
  would still fill with closed files; and an issue's root would follow its ancestor's status, not
  its own, so a close or reopen would move files it did not touch.
- **A `config.yaml` key that opts a store in.** It would let each repository choose the layout. But
  the format version already gates it, and a second switch could disagree with the files: editing
  the key moves nothing, so a store would claim one layout while holding the other. With the format
  alone, `capcom upgrade` is the one place the switch flips, and it moves the files as it does.
- **`capcom check` reporting misplaced issues without moving them.** check would stay read-only.
  But every hand edit of `status:` and every merge that crossed a close would then fail check until
  someone moved files by hand, and the post-merge hook could only report. The move is mechanical,
  its one right answer read off the file's own status, so check makes it, prints it, and warns
  under another session's Tree lock as any write does. Only the case with no mechanical answer,
  the same id in both roots, stays a problem.
