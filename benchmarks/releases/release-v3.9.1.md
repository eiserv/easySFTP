# easySFTP benchmark: release v3.9.1

| Field | Value |
|---|---|
| Kind | release (official reference) |
| Version | `v3.9.1` |
| Recorded | 2026-12-25T15:23:04Z |
| Commit | `7f9ab084621c8ad7f0eb83881b8f7653f1e203c4` |
| Workflow run | https://github.com/eiserv/easySFTP/actions/runs/51806442020 |
| Raw data | [release-v3.9.1.json](release-v3.9.1.json) |
| Flat export | [release-v3.9.1.csv](release-v3.9.1.csv) |

## easySFTP benchmark

| Setting | Value |
|---|---|
| Candidate | `v3.9.1 (7f9ab08)` |
| Baseline | `none` |
| Repeats per scenario | 3 |
| Runner | Linux 7.0.0-48-generic, 4 cpu |
| Link profiles | the real line |
| Settings | easySFTP defaults (no advanced.* overrides): connections auto, concurrency auto, request_concurrency auto, retries 2, timeout 30s, mode overlay |

### The link

| Profile | When | RTT p50 | RTT p90 | Handshake | Control 1 stream | Control N streams | Host load |
|---|---|---|---|---|---|---|---|
| baseline | start | 12.88 ms | 13.02 ms | 406.35 ms | 0.25 MiB/s | 0.83 MiB/s | n/a |
| baseline | end | 12.96 ms | 13.32 ms | 385.76 ms | 0.35 MiB/s | 1.21 MiB/s | n/a |

No link shaping was requested: every profile here is the real line.

The control measurement uses `x/crypto/ssh` and `pkg/sftp` directly, never easySFTP's uploader. It separates "the line is slow" from "easySFTP is slow", and a single-stream control close to a scenario's own MiB/s means the run was network bound, where a code delta says nothing.

### Throughput

| Scenario | Build | Profile | Files | Size | Median | Min | Max | MAD | MiB/s | files/s | Retries | Errors | Failed runs | Delta |
|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|
| small | candidate | baseline | 300 | 1.2 MiB | 5588 ms | 5556 ms | 5681 ms | 32 ms | 0.21 | 53.69 | 0 | 0 | 0 | - |
| mixed | candidate | baseline | 56 | 11.6 MiB | 11725 ms | 9584 ms | 15750 ms | 2141 ms | 0.99 | 4.78 | 0 | 0 | 0 | - |
| large | candidate | baseline | 2 | 32 MiB | 51195 ms | 51069 ms | 51344 ms | 126 ms | 0.63 | 0.04 | 0 | 0 | 0 | - |

Delta compares each build's median against the `candidate` build **on the same link profile**; negative is faster. MAD is the median absolute deviation of the repeats. A delta marked *(noise)* has not been shown to be real: a difference counts only when the two builds' repeats do not overlap at all and it exceeds twice their combined spread (1.4826 × √(MAD² + MAD²)).

### Resources (median per run)

| Scenario | Build | Profile | User CPU | Sys CPU | CPU % | Peak RSS | Go allocs | GCs | GC pause | Peak goroutines | Net sent |
|---|---|---|---|---|---|---|---|---|---|---|---|
| small | candidate | baseline | 249.23 ms | 317.51 ms | 10.17% | 13.7 MiB | 12.5 MiB | 5 | 3.684178 ms | 285 | 1.4 MiB |
| mixed | candidate | baseline | 249.3 ms | 337.62 ms | 5.08% | 14.6 MiB | 5.6 MiB | 3 | 1.312726 ms | 1321 | 11.7 MiB |
| large | candidate | baseline | 547.54 ms | 631.99 ms | 2.29% | 9.2 MiB | 1.5 MiB | 0 | 0 ms | 159 | 32.1 MiB |

### Where the time goes

Phases are wall clock and add up to roughly the run's duration. Operation totals are **cumulative across parallel workers** and are normally larger than the phase they belong to; read them for their share and their per-call cost, never as wall clock.

<details><summary><code>small</code> phases and round-trips</summary>

| Build | Profile | Phase | Wall |
|---|---|---|---|
| candidate | baseline | upload | 5020.54 ms |
| candidate | baseline | connect | 423.54 ms |
| candidate | baseline | sweep_stale_temps | 60.24 ms |
| candidate | baseline | create_dirs | 44.57 ms |
| candidate | baseline | cleanup | 13.64 ms |
| candidate | baseline | local_scan | 6.05 ms |

| Build | Profile | Operation | Count | Cumulative | Avg | p50 | p90 | p99 | Max |
|---|---|---|---|---|---|---|---|---|---|
| candidate | baseline | file_upload | 300 | 270233.69 ms | 900.78 ms | 550.87 ms | 2491.35 ms | 2796.96 ms | 3012.26 ms |
| candidate | baseline | sftp_write | 300 | 105583.41 ms | 351.94 ms | 178.47 ms | 833.37 ms | 1722.33 ms | 1812.54 ms |
| candidate | baseline | sftp_rename | 300 | 42101.31 ms | 140.34 ms | 44.19 ms | 446.14 ms | 1275.93 ms | 1287.95 ms |
| candidate | baseline | sftp_open | 300 | 32107.27 ms | 107.02 ms | 39.27 ms | 354.12 ms | 800.72 ms | 1268.33 ms |
| candidate | baseline | sftp_chmod | 300 | 27389.62 ms | 91.3 ms | 56.43 ms | 230.2 ms | 661.17 ms | 1169.97 ms |
| candidate | baseline | sftp_readdir | 9 | 484.7 ms | 53.86 ms | 52.29 ms | 59.8 ms | 59.8 ms | 59.8 ms |
| candidate | baseline | ssh_connect | 1 | 384.63 ms | 384.63 ms | 384.63 ms | 384.63 ms | 384.63 ms | 384.63 ms |
| candidate | baseline | sftp_mkdirall | 8 | 351.95 ms | 43.99 ms | 44.04 ms | 44.33 ms | 44.33 ms | 44.33 ms |
| candidate | baseline | sftp_realpath | 3 | 38.88 ms | 12.96 ms | 12.98 ms | 13.09 ms | 13.09 ms | 13.09 ms |

</details>

<details><summary><code>mixed</code> phases and round-trips</summary>

| Build | Profile | Phase | Wall |
|---|---|---|---|
| candidate | baseline | upload | 10930.78 ms |
| candidate | baseline | connect | 436 ms |
| candidate | baseline | sweep_stale_temps | 65.89 ms |
| candidate | baseline | create_dirs | 52.99 ms |
| candidate | baseline | cleanup | 14.63 ms |
| candidate | baseline | local_scan | 1.59 ms |

| Build | Profile | Operation | Count | Cumulative | Avg | p50 | p90 | p99 | Max |
|---|---|---|---|---|---|---|---|---|---|
| candidate | baseline | file_upload | 56 | 231158.11 ms | 4127.82 ms | 4424.93 ms | 7400.96 ms | 10929.8 ms | 10929.8 ms |
| candidate | baseline | sftp_write | 56 | 101328.03 ms | 1809.43 ms | 1151.23 ms | 3671.95 ms | 8141.3 ms | 8141.3 ms |
| candidate | baseline | sftp_chmod | 56 | 28555.25 ms | 509.92 ms | 458.19 ms | 1164.1 ms | 1448.16 ms | 1448.16 ms |
| candidate | baseline | sftp_rename | 56 | 22915.14 ms | 409.2 ms | 384.47 ms | 1029.9 ms | 1414.62 ms | 1414.62 ms |
| candidate | baseline | sftp_open | 56 | 808.53 ms | 14.44 ms | 14.09 ms | 15.31 ms | 19.68 ms | 19.68 ms |
| candidate | baseline | sftp_readdir | 9 | 552.46 ms | 61.38 ms | 65.14 ms | 65.63 ms | 65.63 ms | 65.63 ms |
| candidate | baseline | ssh_connect | 1 | 393.14 ms | 393.14 ms | 393.14 ms | 393.14 ms | 393.14 ms | 393.14 ms |
| candidate | baseline | sftp_mkdirall | 8 | 383.95 ms | 47.99 ms | 52.6 ms | 52.8 ms | 52.8 ms | 52.8 ms |
| candidate | baseline | sftp_realpath | 3 | 38.99 ms | 13 ms | 12.94 ms | 13.2 ms | 13.2 ms | 13.2 ms |

</details>

<details><summary><code>large</code> phases and round-trips</summary>

| Build | Profile | Phase | Wall |
|---|---|---|---|
| candidate | baseline | upload | 50650.02 ms |
| candidate | baseline | connect | 420.35 ms |
| candidate | baseline | sweep_stale_temps | 52.96 ms |
| candidate | baseline | create_dirs | 39.24 ms |
| candidate | baseline | cleanup | 13.35 ms |
| candidate | baseline | local_scan | 0.39 ms |

| Build | Profile | Operation | Count | Cumulative | Avg | p50 | p90 | p99 | Max |
|---|---|---|---|---|---|---|---|---|---|
| candidate | baseline | file_upload | 2 | 94650.83 ms | 47325.42 ms | 50649.9 ms | 50649.9 ms | 50649.9 ms | 50649.9 ms |
| candidate | baseline | sftp_write | 2 | 94125.69 ms | 47062.85 ms | 50197.28 ms | 50197.28 ms | 50197.28 ms | 50197.28 ms |
| candidate | baseline | ssh_connect | 1 | 381.14 ms | 381.14 ms | 381.14 ms | 381.14 ms | 381.14 ms | 381.14 ms |
| candidate | baseline | sftp_readdir | 3 | 158.11 ms | 52.7 ms | 52.69 ms | 52.83 ms | 52.83 ms | 52.83 ms |
| candidate | baseline | sftp_mkdirall | 2 | 78.13 ms | 39.07 ms | 39.09 ms | 39.09 ms | 39.09 ms | 39.09 ms |
| candidate | baseline | sftp_realpath | 3 | 39.19 ms | 13.06 ms | 13.02 ms | 13.3 ms | 13.3 ms | 13.3 ms |
| candidate | baseline | sftp_rename | 2 | 26.77 ms | 13.39 ms | 13.44 ms | 13.44 ms | 13.44 ms | 13.44 ms |
| candidate | baseline | sftp_chmod | 2 | 26.52 ms | 13.26 ms | 13.4 ms | 13.4 ms | 13.4 ms | 13.4 ms |
| candidate | baseline | sftp_open | 2 | 26.52 ms | 13.26 ms | 13.34 ms | 13.34 ms | 13.34 ms | 13.34 ms |

</details>

### Delete sweeps

The pre-clean before every measured run wipes the tree the previous repeat left behind, which makes it a pure delete sweep. It costs no extra time (it has always run) and its numbers never enter the upload tables above. Sweeps that found an empty directory are not counted.

| Scenario | Build | Profile | Sweeps | Files deleted | Median | files/s | remote_scan | delete_sweep |
|---|---|---|---|---|---|---|---|---|
| large | candidate | baseline | 2 | 2 | 540 ms | 3.7 | 105.22 ms | 27.95 ms |
| mixed | candidate | baseline | 2 | 56 | 606 ms | 92.41 | 107.33 ms | 65.53 ms |
| small | candidate | baseline | 2 | 300 | 745 ms | 402.68 | 119.08 ms | 201.2 ms |

| Scenario | Build | Profile | Operation | Count | Cumulative | p50 | p90 | p99 | Max |
|---|---|---|---|---|---|---|---|---|---|
| large | candidate | baseline | ssh_connect | 1 | 390.25 ms | 390.25 ms | 390.25 ms | 390.25 ms | 390.25 ms |
| large | candidate | baseline | sftp_readdir | 3 | 157.43 ms | 52.46 ms | 52.63 ms | 52.63 ms | 52.63 ms |
| large | candidate | baseline | sftp_rmdir | 2 | 27.34 ms | 13.9 ms | 13.9 ms | 13.9 ms | 13.9 ms |
| large | candidate | baseline | sftp_remove | 2 | 27.03 ms | 13.56 ms | 13.56 ms | 13.56 ms | 13.56 ms |
| mixed | candidate | baseline | sftp_remove | 56 | 1716.08 ms | 26.4 ms | 46.21 ms | 46.96 ms | 46.96 ms |
| mixed | candidate | baseline | sftp_readdir | 9 | 478.48 ms | 52.41 ms | 55.41 ms | 55.41 ms | 55.41 ms |
| mixed | candidate | baseline | ssh_connect | 1 | 419.5 ms | 419.5 ms | 419.5 ms | 419.5 ms | 419.5 ms |
| mixed | candidate | baseline | sftp_rmdir | 8 | 116.24 ms | 14.27 ms | 16.45 ms | 16.45 ms | 16.45 ms |
| small | candidate | baseline | sftp_remove | 300 | 9991.13 ms | 35.12 ms | 44.79 ms | 50.54 ms | 51.27 ms |
| small | candidate | baseline | sftp_readdir | 9 | 523.33 ms | 57.5 ms | 66.27 ms | 66.27 ms | 66.27 ms |
| small | candidate | baseline | ssh_connect | 1 | 387.4 ms | 387.4 ms | 387.4 ms | 387.4 ms | 387.4 ms |
| small | candidate | baseline | sftp_rmdir | 8 | 193.83 ms | 26.82 ms | 29.96 ms | 29.96 ms | 29.96 ms |

Data only: these numbers set no threshold and fail no build. Collected to evaluate the single-connection ceiling discussed in issue #158 and to show where a run spends its time.
