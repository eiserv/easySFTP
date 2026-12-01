# easySFTP benchmark: release v3.8.7

| Field | Value |
|---|---|
| Kind | release (official reference) |
| Version | `v3.8.7` |
| Recorded | 2026-12-01T18:11:14Z |
| Commit | `18677933a5ad60ff84bc7fd13dc29d690167cce9` |
| Workflow run | https://github.com/eiserv/easySFTP/actions/runs/46709157223 |
| Raw data | [release-v3.8.7.json](release-v3.8.7.json) |
| Flat export | [release-v3.8.7.csv](release-v3.8.7.csv) |

## easySFTP benchmark

| Setting | Value |
|---|---|
| Candidate | `v3.8.7 (1867793)` |
| Baseline | `none` |
| Repeats per scenario | 3 |
| Runner | Linux 7.0.0-44-generic, 4 cpu |
| Link profiles | the real line |
| Settings | easySFTP defaults (no advanced.* overrides): connections auto, concurrency auto, request_concurrency auto, retries 2, timeout 30s, mode overlay |

### The link

| Profile | When | RTT p50 | RTT p90 | Handshake | Control 1 stream | Control N streams | Host load |
|---|---|---|---|---|---|---|---|
| baseline | start | 13.59 ms | 13.8 ms | 456.81 ms | 0.42 MiB/s | 1.24 MiB/s | n/a |
| baseline | end | 13.7 ms | 14.99 ms | 419.48 ms | 0.4 MiB/s | 1.22 MiB/s | n/a |

No link shaping was requested: every profile here is the real line.

The control measurement uses `x/crypto/ssh` and `pkg/sftp` directly, never easySFTP's uploader. It separates "the line is slow" from "easySFTP is slow", and a single-stream control close to a scenario's own MiB/s means the run was network bound, where a code delta says nothing.

### Throughput

| Scenario | Build | Profile | Files | Size | Median | Min | Max | MAD | MiB/s | files/s | Retries | Errors | Failed runs | Delta |
|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|
| small | candidate | baseline | 300 | 1.2 MiB | 3849 ms | 3651 ms | 4481 ms | 198 ms | 0.3 | 77.94 | 0 | 0 | 0 | - |
| mixed | candidate | baseline | 56 | 11.6 MiB | 10194 ms | 10009 ms | 10471 ms | 185 ms | 1.14 | 5.49 | 0 | 0 | 0 | - |
| large | candidate | baseline | 2 | 32 MiB | 40276 ms | 37922 ms | 41095 ms | 819 ms | 0.79 | 0.05 | 0 | 0 | 0 | - |

Delta compares each build's median against the `candidate` build **on the same link profile**; negative is faster. MAD is the median absolute deviation of the repeats. A delta marked *(noise)* has not been shown to be real: a difference counts only when the two builds' repeats do not overlap at all and it exceeds twice their combined spread (1.4826 × √(MAD² + MAD²)).

### Resources (median per run)

| Scenario | Build | Profile | User CPU | Sys CPU | CPU % | Peak RSS | Go allocs | GCs | GC pause | Peak goroutines | Net sent |
|---|---|---|---|---|---|---|---|---|---|---|---|
| small | candidate | baseline | 222.18 ms | 265.26 ms | 13.34% | 14 MiB | 12.4 MiB | 5 | 2.905162 ms | 476 | 1.4 MiB |
| mixed | candidate | baseline | 274.51 ms | 326.14 ms | 6% | 14.7 MiB | 5.5 MiB | 3 | 1.802539 ms | 1183 | 11.7 MiB |
| large | candidate | baseline | 534.34 ms | 613.39 ms | 2.88% | 9.3 MiB | 1.3 MiB | 0 | 0 ms | 159 | 32.1 MiB |

### Where the time goes

Phases are wall clock and add up to roughly the run's duration. Operation totals are **cumulative across parallel workers** and are normally larger than the phase they belong to; read them for their share and their per-call cost, never as wall clock.

<details><summary><code>small</code> phases and round-trips</summary>

| Build | Profile | Phase | Wall |
|---|---|---|---|
| candidate | baseline | upload | 3212.82 ms |
| candidate | baseline | connect | 470.6 ms |
| candidate | baseline | sweep_stale_temps | 59.21 ms |
| candidate | baseline | cleanup | 56.98 ms |
| candidate | baseline | create_dirs | 43.68 ms |
| candidate | baseline | local_scan | 5.99 ms |

| Build | Profile | Operation | Count | Cumulative | Avg | p50 | p90 | p99 | Max |
|---|---|---|---|---|---|---|---|---|---|
| candidate | baseline | file_upload | 300 | 189731.73 ms | 632.44 ms | 490.51 ms | 1498.87 ms | 1612.72 ms | 1613.15 ms |
| candidate | baseline | sftp_write | 300 | 67130.57 ms | 223.77 ms | 180.37 ms | 526.09 ms | 571.06 ms | 580.7 ms |
| candidate | baseline | sftp_chmod | 300 | 24504.12 ms | 81.68 ms | 60.92 ms | 174.49 ms | 274.51 ms | 439.89 ms |
| candidate | baseline | sftp_open | 300 | 22724.01 ms | 75.75 ms | 44.75 ms | 181.84 ms | 342.35 ms | 469.04 ms |
| candidate | baseline | sftp_rename | 300 | 20144.27 ms | 67.15 ms | 43.34 ms | 161.61 ms | 337.93 ms | 356.83 ms |
| candidate | baseline | sftp_readdir | 9 | 510.33 ms | 56.7 ms | 56.3 ms | 58.81 ms | 58.81 ms | 58.81 ms |
| candidate | baseline | ssh_connect | 1 | 429.63 ms | 429.63 ms | 429.63 ms | 429.63 ms | 429.63 ms | 429.63 ms |
| candidate | baseline | sftp_mkdirall | 8 | 345.02 ms | 43.13 ms | 43.27 ms | 43.45 ms | 43.45 ms | 43.45 ms |
| candidate | baseline | sftp_realpath | 3 | 41.15 ms | 13.72 ms | 13.7 ms | 13.79 ms | 13.79 ms | 13.79 ms |

</details>

<details><summary><code>mixed</code> phases and round-trips</summary>

| Build | Profile | Phase | Wall |
|---|---|---|---|
| candidate | baseline | upload | 9546.93 ms |
| candidate | baseline | connect | 461.52 ms |
| candidate | baseline | cleanup | 113.15 ms |
| candidate | baseline | sweep_stale_temps | 56.81 ms |
| candidate | baseline | create_dirs | 43.71 ms |
| candidate | baseline | local_scan | 1.66 ms |

| Build | Profile | Operation | Count | Cumulative | Avg | p50 | p90 | p99 | Max |
|---|---|---|---|---|---|---|---|---|---|
| candidate | baseline | file_upload | 56 | 229815.93 ms | 4103.86 ms | 4466.76 ms | 5622.36 ms | 9546.28 ms | 9546.28 ms |
| candidate | baseline | sftp_write | 56 | 93672.6 ms | 1672.73 ms | 996.25 ms | 3514.39 ms | 7416.84 ms | 7416.84 ms |
| candidate | baseline | sftp_chmod | 56 | 23449.99 ms | 418.75 ms | 466.88 ms | 855.85 ms | 1352.59 ms | 1352.59 ms |
| candidate | baseline | sftp_rename | 56 | 21099.38 ms | 376.77 ms | 381.26 ms | 928.1 ms | 1016.1 ms | 1016.1 ms |
| candidate | baseline | sftp_open | 56 | 891.85 ms | 15.93 ms | 15.52 ms | 18.05 ms | 18.62 ms | 18.62 ms |
| candidate | baseline | sftp_readdir | 9 | 502.23 ms | 55.8 ms | 55.82 ms | 56.39 ms | 56.39 ms | 56.39 ms |
| candidate | baseline | ssh_connect | 1 | 419 ms | 419 ms | 419 ms | 419 ms | 419 ms | 419 ms |
| candidate | baseline | sftp_mkdirall | 8 | 342.13 ms | 42.77 ms | 42.3 ms | 43.22 ms | 43.22 ms | 43.22 ms |
| candidate | baseline | sftp_realpath | 3 | 42.5 ms | 14.17 ms | 13.69 ms | 14.27 ms | 14.27 ms | 14.27 ms |

</details>

<details><summary><code>large</code> phases and round-trips</summary>

| Build | Profile | Phase | Wall |
|---|---|---|---|
| candidate | baseline | upload | 39633.88 ms |
| candidate | baseline | connect | 460.72 ms |
| candidate | baseline | sweep_stale_temps | 55.97 ms |
| candidate | baseline | create_dirs | 42.76 ms |
| candidate | baseline | cleanup | 28.22 ms |
| candidate | baseline | local_scan | 0.3 ms |

| Build | Profile | Operation | Count | Cumulative | Avg | p50 | p90 | p99 | Max |
|---|---|---|---|---|---|---|---|---|---|
| candidate | baseline | file_upload | 2 | 78219.53 ms | 39109.77 ms | 39633.4 ms | 39633.4 ms | 39633.4 ms | 39633.4 ms |
| candidate | baseline | sftp_write | 2 | 77713.39 ms | 38856.7 ms | 39588.87 ms | 39588.87 ms | 39588.87 ms | 39588.87 ms |
| candidate | baseline | ssh_connect | 1 | 419.28 ms | 419.28 ms | 419.28 ms | 419.28 ms | 419.28 ms | 419.28 ms |
| candidate | baseline | sftp_readdir | 3 | 166.95 ms | 55.65 ms | 55.55 ms | 55.86 ms | 55.86 ms | 55.86 ms |
| candidate | baseline | sftp_mkdirall | 2 | 84.11 ms | 42.06 ms | 42.62 ms | 42.62 ms | 42.62 ms | 42.62 ms |
| candidate | baseline | sftp_realpath | 3 | 42.13 ms | 14.04 ms | 13.94 ms | 14.18 ms | 14.18 ms | 14.18 ms |
| candidate | baseline | sftp_rename | 2 | 30.82 ms | 15.41 ms | 16.73 ms | 16.73 ms | 16.73 ms | 16.73 ms |
| candidate | baseline | sftp_open | 2 | 28.74 ms | 14.37 ms | 14.78 ms | 14.78 ms | 14.78 ms | 14.78 ms |
| candidate | baseline | sftp_chmod | 2 | 27.55 ms | 13.78 ms | 13.86 ms | 13.86 ms | 13.86 ms | 13.86 ms |

</details>

### Delete sweeps

The pre-clean before every measured run wipes the tree the previous repeat left behind, which makes it a pure delete sweep. It costs no extra time (it has always run) and its numbers never enter the upload tables above. Sweeps that found an empty directory are not counted.

| Scenario | Build | Profile | Sweeps | Files deleted | Median | files/s | remote_scan | delete_sweep |
|---|---|---|---|---|---|---|---|---|
| large | candidate | baseline | 2 | 2 | 643 ms | 3.11 | 113.84 ms | 30.11 ms |
| mixed | candidate | baseline | 2 | 56 | 698 ms | 80.23 | 120.47 ms | 65.56 ms |
| small | candidate | baseline | 2 | 300 | 844 ms | 355.45 | 134.19 ms | 184.62 ms |

| Scenario | Build | Profile | Operation | Count | Cumulative | p50 | p90 | p99 | Max |
|---|---|---|---|---|---|---|---|---|---|
| large | candidate | baseline | ssh_connect | 1 | 427.02 ms | 427.02 ms | 427.02 ms | 427.02 ms | 427.02 ms |
| large | candidate | baseline | sftp_readdir | 4 | 224.83 ms | 56.58 ms | 56.87 ms | 56.87 ms | 56.87 ms |
| large | candidate | baseline | sftp_rmdir | 2 | 29.22 ms | 14.84 ms | 14.84 ms | 14.84 ms | 14.84 ms |
| large | candidate | baseline | sftp_remove | 2 | 28.29 ms | 14.2 ms | 14.2 ms | 14.2 ms | 14.2 ms |
| mixed | candidate | baseline | sftp_remove | 56 | 1756.83 ms | 28.78 ms | 47.15 ms | 48.31 ms | 48.31 ms |
| mixed | candidate | baseline | sftp_readdir | 10 | 602.02 ms | 62.17 ms | 63.67 ms | 63.67 ms | 63.67 ms |
| mixed | candidate | baseline | ssh_connect | 1 | 437.65 ms | 437.65 ms | 437.65 ms | 437.65 ms | 437.65 ms |
| mixed | candidate | baseline | sftp_rmdir | 8 | 117.41 ms | 14.6 ms | 15.37 ms | 15.37 ms | 15.37 ms |
| small | candidate | baseline | sftp_remove | 300 | 9372.49 ms | 30.67 ms | 53.98 ms | 54.61 ms | 54.68 ms |
| small | candidate | baseline | sftp_readdir | 10 | 640.03 ms | 62.94 ms | 73.87 ms | 73.87 ms | 73.87 ms |
| small | candidate | baseline | ssh_connect | 1 | 423.21 ms | 423.21 ms | 423.21 ms | 423.21 ms | 423.21 ms |
| small | candidate | baseline | sftp_rmdir | 8 | 142.28 ms | 16.6 ms | 27.03 ms | 27.03 ms | 27.03 ms |

Data only: these numbers set no threshold and fail no build. Collected to evaluate the single-connection ceiling discussed in issue #158 and to show where a run spends its time.
