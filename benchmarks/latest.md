# easySFTP benchmark: release v3.9.0

| Field | Value |
|---|---|
| Kind | release (official reference) |
| Version | `v3.9.0` |
| Recorded | 2026-12-04T12:05:42Z |
| Commit | `798c1afd36aa8e726aed1590bfd9c98a6f3fa527` |
| Workflow run | https://github.com/eiserv/easySFTP/actions/runs/47330981395 |
| Raw data | [release-v3.9.0.json](release-v3.9.0.json) |
| Flat export | [release-v3.9.0.csv](release-v3.9.0.csv) |

## easySFTP benchmark

| Setting | Value |
|---|---|
| Candidate | `v3.9.0 (798c1af)` |
| Baseline | `none` |
| Repeats per scenario | 3 |
| Runner | Linux 7.0.0-44-generic, 4 cpu |
| Link profiles | the real line |
| Settings | easySFTP defaults (no advanced.* overrides): connections auto, concurrency auto, request_concurrency auto, retries 2, timeout 30s, mode overlay |

### The link

| Profile | When | RTT p50 | RTT p90 | Handshake | Control 1 stream | Control N streams | Host load |
|---|---|---|---|---|---|---|---|
| baseline | start | 13.07 ms | 13.36 ms | 431.7 ms | 0.38 MiB/s | 1.23 MiB/s | n/a |
| baseline | end | 13.06 ms | 13.22 ms | 397.19 ms | 0.44 MiB/s | 1.31 MiB/s | n/a |

No link shaping was requested: every profile here is the real line.

The control measurement uses `x/crypto/ssh` and `pkg/sftp` directly, never easySFTP's uploader. It separates "the line is slow" from "easySFTP is slow", and a single-stream control close to a scenario's own MiB/s means the run was network bound, where a code delta says nothing.

### Throughput

| Scenario | Build | Profile | Files | Size | Median | Min | Max | MAD | MiB/s | files/s | Retries | Errors | Failed runs | Delta |
|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|
| small | candidate | baseline | 300 | 1.2 MiB | 4165 ms | 3902 ms | 4259 ms | 94 ms | 0.28 | 72.03 | 0 | 0 | 0 | - |
| mixed | candidate | baseline | 56 | 11.6 MiB | 11155 ms | 11017 ms | 11216 ms | 61 ms | 1.04 | 5.02 | 0 | 0 | 0 | - |
| large | candidate | baseline | 2 | 32 MiB | 41280 ms | 39566 ms | 42665 ms | 1385 ms | 0.78 | 0.05 | 0 | 0 | 0 | - |

Delta compares each build's median against the `candidate` build **on the same link profile**; negative is faster. MAD is the median absolute deviation of the repeats. A delta marked *(noise)* has not been shown to be real: a difference counts only when the two builds' repeats do not overlap at all and it exceeds twice their combined spread (1.4826 × √(MAD² + MAD²)).

### Resources (median per run)

| Scenario | Build | Profile | User CPU | Sys CPU | CPU % | Peak RSS | Go allocs | GCs | GC pause | Peak goroutines | Net sent |
|---|---|---|---|---|---|---|---|---|---|---|---|
| small | candidate | baseline | 217.02 ms | 305.63 ms | 12.78% | 13.6 MiB | 12.4 MiB | 5 | 2.333052 ms | 452 | 1.4 MiB |
| mixed | candidate | baseline | 273.55 ms | 321.07 ms | 5.36% | 13.9 MiB | 5.4 MiB | 3 | 1.810939 ms | 1114 | 11.7 MiB |
| large | candidate | baseline | 520.02 ms | 590.1 ms | 2.67% | 9.2 MiB | 1.3 MiB | 0 | 0 ms | 159 | 32.1 MiB |

### Where the time goes

Phases are wall clock and add up to roughly the run's duration. Operation totals are **cumulative across parallel workers** and are normally larger than the phase they belong to; read them for their share and their per-call cost, never as wall clock.

<details><summary><code>small</code> phases and round-trips</summary>

| Build | Profile | Phase | Wall |
|---|---|---|---|
| candidate | baseline | upload | 3526.98 ms |
| candidate | baseline | connect | 457.3 ms |
| candidate | baseline | sweep_stale_temps | 68.16 ms |
| candidate | baseline | cleanup | 54.02 ms |
| candidate | baseline | create_dirs | 46.92 ms |
| candidate | baseline | local_scan | 5.75 ms |

| Build | Profile | Operation | Count | Cumulative | Avg | p50 | p90 | p99 | Max |
|---|---|---|---|---|---|---|---|---|---|
| candidate | baseline | file_upload | 300 | 206190.35 ms | 687.3 ms | 370.51 ms | 1683.01 ms | 2258.08 ms | 2386.85 ms |
| candidate | baseline | sftp_write | 300 | 71007.55 ms | 236.69 ms | 117.34 ms | 655.81 ms | 795.95 ms | 796.48 ms |
| candidate | baseline | sftp_chmod | 300 | 24220.03 ms | 80.73 ms | 54.99 ms | 190 ms | 341.19 ms | 516.21 ms |
| candidate | baseline | sftp_open | 300 | 22845.41 ms | 76.15 ms | 34.76 ms | 200.75 ms | 608.38 ms | 671.5 ms |
| candidate | baseline | sftp_rename | 300 | 20178.36 ms | 67.26 ms | 39.29 ms | 193.61 ms | 341.38 ms | 341.55 ms |
| candidate | baseline | sftp_readdir | 9 | 606.7 ms | 67.41 ms | 67.5 ms | 67.8 ms | 67.8 ms | 67.8 ms |
| candidate | baseline | ssh_connect | 1 | 417.67 ms | 417.67 ms | 417.67 ms | 417.67 ms | 417.67 ms | 417.67 ms |
| candidate | baseline | sftp_mkdirall | 8 | 335.82 ms | 41.98 ms | 41.77 ms | 46.28 ms | 46.28 ms | 46.28 ms |
| candidate | baseline | sftp_realpath | 3 | 39.62 ms | 13.21 ms | 13.18 ms | 13.35 ms | 13.35 ms | 13.35 ms |

</details>

<details><summary><code>mixed</code> phases and round-trips</summary>

| Build | Profile | Phase | Wall |
|---|---|---|---|
| candidate | baseline | upload | 10426.72 ms |
| candidate | baseline | connect | 490.68 ms |
| candidate | baseline | cleanup | 109.16 ms |
| candidate | baseline | sweep_stale_temps | 55.98 ms |
| candidate | baseline | create_dirs | 42.24 ms |
| candidate | baseline | local_scan | 1.67 ms |

| Build | Profile | Operation | Count | Cumulative | Avg | p50 | p90 | p99 | Max |
|---|---|---|---|---|---|---|---|---|---|
| candidate | baseline | file_upload | 56 | 217036.56 ms | 3875.65 ms | 3975.14 ms | 6499.63 ms | 10426.16 ms | 10426.16 ms |
| candidate | baseline | sftp_write | 56 | 87097.34 ms | 1555.31 ms | 998.53 ms | 2729.28 ms | 8047.5 ms | 8047.5 ms |
| candidate | baseline | sftp_chmod | 56 | 26746.01 ms | 477.61 ms | 499.04 ms | 927.3 ms | 1168.47 ms | 1168.47 ms |
| candidate | baseline | sftp_rename | 56 | 20170.44 ms | 360.19 ms | 323.01 ms | 868.11 ms | 1255.56 ms | 1255.56 ms |
| candidate | baseline | sftp_open | 56 | 970.66 ms | 17.33 ms | 14.53 ms | 26.81 ms | 27.71 ms | 27.71 ms |
| candidate | baseline | sftp_readdir | 9 | 493.94 ms | 54.88 ms | 55.58 ms | 55.63 ms | 55.63 ms | 55.63 ms |
| candidate | baseline | ssh_connect | 1 | 450.68 ms | 450.68 ms | 450.68 ms | 450.68 ms | 450.68 ms | 450.68 ms |
| candidate | baseline | sftp_mkdirall | 8 | 332.06 ms | 41.51 ms | 41.68 ms | 42.14 ms | 42.14 ms | 42.14 ms |
| candidate | baseline | sftp_realpath | 3 | 39.98 ms | 13.33 ms | 13.38 ms | 13.41 ms | 13.41 ms | 13.41 ms |

</details>

<details><summary><code>large</code> phases and round-trips</summary>

| Build | Profile | Phase | Wall |
|---|---|---|---|
| candidate | baseline | upload | 40666.3 ms |
| candidate | baseline | connect | 461.36 ms |
| candidate | baseline | sweep_stale_temps | 62.13 ms |
| candidate | baseline | create_dirs | 41.18 ms |
| candidate | baseline | cleanup | 27.06 ms |
| candidate | baseline | local_scan | 0.46 ms |

| Build | Profile | Operation | Count | Cumulative | Avg | p50 | p90 | p99 | Max |
|---|---|---|---|---|---|---|---|---|---|
| candidate | baseline | file_upload | 2 | 75415.66 ms | 37707.83 ms | 40666.18 ms | 40666.18 ms | 40666.18 ms | 40666.18 ms |
| candidate | baseline | sftp_write | 2 | 74921.97 ms | 37460.99 ms | 40176.27 ms | 40176.27 ms | 40176.27 ms | 40176.27 ms |
| candidate | baseline | ssh_connect | 1 | 417.51 ms | 417.51 ms | 417.51 ms | 417.51 ms | 417.51 ms | 417.51 ms |
| candidate | baseline | sftp_readdir | 3 | 185.32 ms | 61.77 ms | 61.75 ms | 61.97 ms | 61.97 ms | 61.97 ms |
| candidate | baseline | sftp_mkdirall | 2 | 82.03 ms | 41.02 ms | 41.13 ms | 41.13 ms | 41.13 ms | 41.13 ms |
| candidate | baseline | sftp_realpath | 3 | 39.52 ms | 13.17 ms | 13.23 ms | 13.4 ms | 13.4 ms | 13.4 ms |
| candidate | baseline | sftp_chmod | 2 | 29.29 ms | 14.65 ms | 15.67 ms | 15.67 ms | 15.67 ms | 15.67 ms |
| candidate | baseline | sftp_open | 2 | 27.64 ms | 13.82 ms | 13.97 ms | 13.97 ms | 13.97 ms | 13.97 ms |
| candidate | baseline | sftp_rename | 2 | 26.93 ms | 13.47 ms | 13.53 ms | 13.53 ms | 13.53 ms | 13.53 ms |

</details>

### Delete sweeps

The pre-clean before every measured run wipes the tree the previous repeat left behind, which makes it a pure delete sweep. It costs no extra time (it has always run) and its numbers never enter the upload tables above. Sweeps that found an empty directory are not counted.

| Scenario | Build | Profile | Sweeps | Files deleted | Median | files/s | remote_scan | delete_sweep |
|---|---|---|---|---|---|---|---|---|
| large | candidate | baseline | 2 | 2 | 572 ms | 3.5 | 107.34 ms | 29.24 ms |
| mixed | candidate | baseline | 2 | 56 | 680 ms | 82.35 | 112.22 ms | 77.28 ms |
| small | candidate | baseline | 2 | 300 | 719 ms | 417.25 | 124.89 ms | 182.71 ms |

| Scenario | Build | Profile | Operation | Count | Cumulative | p50 | p90 | p99 | Max |
|---|---|---|---|---|---|---|---|---|---|
| large | candidate | baseline | ssh_connect | 1 | 410.35 ms | 410.35 ms | 410.35 ms | 410.35 ms | 410.35 ms |
| large | candidate | baseline | sftp_readdir | 3 | 160.6 ms | 53.39 ms | 53.84 ms | 53.84 ms | 53.84 ms |
| large | candidate | baseline | sftp_rmdir | 2 | 28.79 ms | 14.72 ms | 14.72 ms | 14.72 ms | 14.72 ms |
| large | candidate | baseline | sftp_remove | 2 | 28.12 ms | 14.2 ms | 14.2 ms | 14.2 ms | 14.2 ms |
| mixed | candidate | baseline | sftp_remove | 56 | 2248.63 ms | 47.9 ms | 54.65 ms | 57.86 ms | 57.86 ms |
| mixed | candidate | baseline | sftp_readdir | 9 | 497.82 ms | 54.52 ms | 57.8 ms | 57.8 ms | 57.8 ms |
| mixed | candidate | baseline | ssh_connect | 1 | 470.38 ms | 470.38 ms | 470.38 ms | 470.38 ms | 470.38 ms |
| mixed | candidate | baseline | sftp_rmdir | 8 | 128.17 ms | 16.29 ms | 18.37 ms | 18.37 ms | 18.37 ms |
| small | candidate | baseline | sftp_remove | 300 | 9541.31 ms | 32.25 ms | 46.79 ms | 52.79 ms | 53.04 ms |
| small | candidate | baseline | sftp_readdir | 9 | 551.72 ms | 58.71 ms | 70.14 ms | 70.14 ms | 70.14 ms |
| small | candidate | baseline | ssh_connect | 1 | 390.77 ms | 390.77 ms | 390.77 ms | 390.77 ms | 390.77 ms |
| small | candidate | baseline | sftp_rmdir | 8 | 139.5 ms | 17.73 ms | 20.03 ms | 20.03 ms | 20.03 ms |

Data only: these numbers set no threshold and fail no build. Collected to evaluate the single-connection ceiling discussed in issue #158 and to show where a run spends its time.
