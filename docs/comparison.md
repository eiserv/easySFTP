# Comparison with other SFTP actions

How easySFTP compares to other open-source GitHub Actions that upload files
over SFTP (and one popular FTP action, for context).

| Feature | easySFTP | [Dylan700/sftp&#8209;upload&#8209;action][dylan] | [SamKirkland/FTP&#8209;Deploy&#8209;Action][sam] | [wlixcc/SFTP&#8209;Deploy&#8209;Action][wlixcc] | [wangyucode/sftp&#8209;upload&#8209;action][wang] |
|---|---|---|---|---|---|
| Protocol | SFTP | SFTP | FTP / FTPS only | SFTP | SFTP |
| Implementation | Go binary | Node.js | Node.js | Docker (rsync) | Python |
| Linux / macOS / Windows | yes / yes / yes | yes / yes / yes | yes / yes / yes | Linux only (Docker) | needs Python on runner |
| Host key verification | yes (pinned fingerprints) | no | n/a | not documented | not documented |
| Atomic per-file upload | yes | no | no | rsync temp file | no |
| Skip unchanged files | yes (SHA256 manifest) | no | yes (state file) | partial (rsync) | yes (MD5 hashes) |
| Delete removed files | yes (tracked, via sync) | yes (full wipe) | yes | yes (full wipe) | yes (tracked) |
| Delete safety guards | yes (root refusal, max_deletes) | no | no | no | no |
| Multiple targets / modes | yes (config file) | multiple mappings | single directory | single directory | single directory |
| Dry run | yes | yes | yes | no | no |

The matrix reflects each project's public documentation as of August 2026.
"Not documented" means the feature was not found in that action's README, not
that it is impossible. SamKirkland's FTP-Deploy-Action is the most widely used
deploy action, but it speaks FTP/FTPS rather than SFTP, so it is listed for
context rather than as a direct SFTP alternative.

The matrix deliberately carries no "actively maintained" row. Feature rows age
slowly and a maintenance row ages in weeks, so it is the one cell most likely
to be wrong when you read it. Each project's releases page answers that
question better: [Dylan700][dylan-rel], [SamKirkland][sam-rel],
[wlixcc][wlixcc-rel], [wangyucode][wang-rel].

## On speed

Nothing in the [benchmark corpus](../benchmarks/README.md) compares easySFTP
to another action, so this page does not either. What the corpus does show is
easySFTP against its own earlier releases on one fixed runner, and against the
single-stream control of the line it ran over.

## Origins

easySFTP is a from-scratch implementation in Go, inspired by
[Dylan700/sftp-upload-action][dylan]. Coming from it?
[migration.md](migration.md) maps every input and shows a before/after
workflow.

[dylan]: https://github.com/Dylan700/sftp-upload-action
[sam]: https://github.com/SamKirkland/FTP-Deploy-Action
[wlixcc]: https://github.com/wlixcc/SFTP-Deploy-Action
[wang]: https://github.com/wangyucode/sftp-upload-action
[dylan-rel]: https://github.com/Dylan700/sftp-upload-action/releases
[sam-rel]: https://github.com/SamKirkland/FTP-Deploy-Action/releases
[wlixcc-rel]: https://github.com/wlixcc/SFTP-Deploy-Action/releases
[wang-rel]: https://github.com/wangyucode/sftp-upload-action/releases
