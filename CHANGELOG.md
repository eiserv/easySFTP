# Changelog

All notable changes to this project will be documented in this file.
New entries are generated automatically by [Release Please](https://github.com/googleapis/release-please)
from [Conventional Commits](https://www.conventionalcommits.org/); this project
adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [3.9.2](https://github.com/eiserv/easySFTP/compare/v3.9.1...v3.9.2) (2027-01-02)


### Bug Fixes

* **config:** validate host inputs before connecting ([#405](https://github.com/eiserv/easySFTP/issues/405)) ([73fd6c9](https://github.com/eiserv/easySFTP/commit/73fd6c91b530fb1eee97f7a39b65afbbc7d226f7))
* **exclude:** read a "]" right after a class negation as a member ([#400](https://github.com/eiserv/easySFTP/issues/400)) ([7be7ce9](https://github.com/eiserv/easySFTP/commit/7be7ce9b960fca660bd601042b544685a0b9cf31))
* let a second Ctrl-C end a run that hangs after it was cancelled ([#402](https://github.com/eiserv/easySFTP/issues/402)) ([af87793](https://github.com/eiserv/easySFTP/commit/af877939b47e36205a859dbb705c2b2dca098a8a))
* **sync:** ignore manifest keys that are not in canonical form ([#399](https://github.com/eiserv/easySFTP/issues/399)) ([1a91101](https://github.com/eiserv/easySFTP/commit/1a9110160575bdc79cbc9d6e2e11b9d659c25791))
* **uploader:** retry a file whose chmod or time change loses the connection ([#401](https://github.com/eiserv/easySFTP/issues/401)) ([eaaedd3](https://github.com/eiserv/easySFTP/commit/eaaedd30bf4077eb6e19d75d6ea5ffd3a87ac508))

## [3.9.1](https://github.com/eiserv/easySFTP/compare/v3.9.0...v3.9.1) (2026-12-25)


### Bug Fixes

* **autotune:** refit upload chains to 6 for the v3.9.0 sweep ([#373](https://github.com/eiserv/easySFTP/issues/373)) ([91fc0d8](https://github.com/eiserv/easySFTP/commit/91fc0d8586851154ec8c8bd654089df2192901aa))
* **gha:** keep file names from running legacy ##[...] workflow commands ([#395](https://github.com/eiserv/easySFTP/issues/395)) ([f10d4c9](https://github.com/eiserv/easySFTP/commit/f10d4c99d6d886a55c19762a2c6c4d0821dea5de))
* **release:** never move the rolling tags back when an older release is repaired ([#394](https://github.com/eiserv/easySFTP/issues/394)) ([805b01a](https://github.com/eiserv/easySFTP/commit/805b01aab78c1fff85109f1a3cbdec41b266ec1d))
* **uploader:** bound the retry cleanup and the final connection close ([#398](https://github.com/eiserv/easySFTP/issues/398)) ([9fbf37a](https://github.com/eiserv/easySFTP/commit/9fbf37a82b439e65c09a6ef3b5498e896ac78f6f))
* **uploader:** charge one outage once, however many pooled connections it drops ([#397](https://github.com/eiserv/easySFTP/issues/397)) ([cbbb4e0](https://github.com/eiserv/easySFTP/commit/cbbb4e0df5926dd8fd346e768420bcf89ddb3e84))


### Performance

* **sync:** read the manifest in pipelined chunks ([#396](https://github.com/eiserv/easySFTP/issues/396)) ([dd78945](https://github.com/eiserv/easySFTP/commit/dd78945a9579777cec625c665f069007a29261be))


### Documentation

* explain the per-flow limit on historical benchmark results ([#372](https://github.com/eiserv/easySFTP/issues/372)) ([b3efc52](https://github.com/eiserv/easySFTP/commit/b3efc52fc2773a8b13ce6c39ef2503e99ee62ac3))
* **readme:** restructure the README and move the comparison to docs ([#374](https://github.com/eiserv/easySFTP/issues/374)) ([6fc7fce](https://github.com/eiserv/easySFTP/commit/6fc7fcea515df103b5c9bb80c2b51c162af2b977))

## [3.9.0](https://github.com/eiserv/easySFTP/compare/v3.8.7...v3.9.0) (2026-12-04)


### Features

* make pkg/gha and pkg/sftptest importable, add a remoteFS seam ([#367](https://github.com/eiserv/easySFTP/issues/367)) ([11a14d5](https://github.com/eiserv/easySFTP/commit/11a14d557f567c21cc7d1875dd8c0552a54966ed))


### Bug Fixes

* **action:** turn off the source build's setup-go cache, document its PATH effect ([#364](https://github.com/eiserv/easySFTP/issues/364)) ([40cdf40](https://github.com/eiserv/easySFTP/commit/40cdf407157c007905739479ba0911f283f6c3fe)), closes [#353](https://github.com/eiserv/easySFTP/issues/353)
* **autotune:** refit the upload chain count to the post-pipelining sweeps ([#368](https://github.com/eiserv/easySFTP/issues/368)) ([d84c808](https://github.com/eiserv/easySFTP/commit/d84c8083c08ebc482b44d443976f317f8621d1dd))
* **config:** bound a pinned advanced.request_concurrency at 256 ([#362](https://github.com/eiserv/easySFTP/issues/362)) ([c5676c8](https://github.com/eiserv/easySFTP/commit/c5676c84404fa3fec4f50022b24264e3c5321702)), closes [#357](https://github.com/eiserv/easySFTP/issues/357)
* **config:** keep the end of each inline exclude line for the matcher ([#360](https://github.com/eiserv/easySFTP/issues/360)) ([9d4b9aa](https://github.com/eiserv/easySFTP/commit/9d4b9aa417ab9c6c2a83de7f8853e569fdc5f309)), closes [#355](https://github.com/eiserv/easySFTP/issues/355)
* refuse multi-line exclude entries, keep dry runs out of the auto cache ([#363](https://github.com/eiserv/easySFTP/issues/363)) ([b4d8b35](https://github.com/eiserv/easySFTP/commit/b4d8b3577fd50a2039b89496e8ba307c293e5ce8)), closes [#358](https://github.com/eiserv/easySFTP/issues/358)
* **uploader:** prune the old directory of a case-only rename under sync ([#359](https://github.com/eiserv/easySFTP/issues/359)) ([a64a2f0](https://github.com/eiserv/easySFTP/commit/a64a2f0e4567596ce589657221371f9d5081580d)), closes [#352](https://github.com/eiserv/easySFTP/issues/352)


### Performance

* **uploader:** skip the stale-temp sweep under clean ([#361](https://github.com/eiserv/easySFTP/issues/361)) ([bab558c](https://github.com/eiserv/easySFTP/commit/bab558c22c7767eb7bf167089520ef8bb3ad5c0e)), closes [#356](https://github.com/eiserv/easySFTP/issues/356)


### Documentation

* **benchmarks:** redraw the analysis gallery from the v3.8.7 sweep and release ([#369](https://github.com/eiserv/easySFTP/issues/369)) ([5e81c26](https://github.com/eiserv/easySFTP/commit/5e81c2616465f6b1e8582508169915da4f38f755))

## [3.8.7](https://github.com/eiserv/easySFTP/compare/v3.8.6...v3.8.7) (2026-12-01)


### Bug Fixes

* **benchmarks:** stop within_noise calling identical builds different two times in three ([#346](https://github.com/eiserv/easySFTP/issues/346)) ([c29dbf0](https://github.com/eiserv/easySFTP/commit/c29dbf0532ff19d4bf826d693bfffd14480fb3ce))
* **config:** warn when a clean deployment wipes an earlier deployment's upload ([#343](https://github.com/eiserv/easySFTP/issues/343)) ([8c5da02](https://github.com/eiserv/easySFTP/commit/8c5da02ba6805d2cccd5ed7279d48babaa1d4c6d))
* **uploader:** leave a previously synced file on the server once it is excluded ([#341](https://github.com/eiserv/easySFTP/issues/341)) ([b827a6b](https://github.com/eiserv/easySFTP/commit/b827a6be15226d2a7045628599a1055d01b78b8e))
* **uploader:** re-apply a changed file mode under sync, cap the retry backoff ([#345](https://github.com/eiserv/easySFTP/issues/345)) ([516507d](https://github.com/eiserv/easySFTP/commit/516507d6533049cca235e02bc1198253f71e46a6))
* **uploader:** report a refused keyboard-interactive as the auth failure it is ([#350](https://github.com/eiserv/easySFTP/issues/350)) ([b34d5a8](https://github.com/eiserv/easySFTP/commit/b34d5a861b479cdd089a84b50dee405e82f00b4e))
* **uploader:** restore a parked .easysftp-tmp.bak instead of deleting the only copy ([#342](https://github.com/eiserv/easySFTP/issues/342)) ([59ddc42](https://github.com/eiserv/easySFTP/commit/59ddc42ca27ab82acdf139c685deceb339e513dd))


### Documentation

* **strategies:** state clean mode's downtime window ([#349](https://github.com/eiserv/easySFTP/issues/349)) ([7fe4d88](https://github.com/eiserv/easySFTP/commit/7fe4d8820e958e7418b9ec0e2942fd76a19bf5f5))

## [3.8.6](https://github.com/eiserv/easySFTP/compare/v3.8.5...v3.8.6) (2026-10-22)


### Bug Fixes

* **uploader:** make exclude patterns actually gitignore-compatible ([#327](https://github.com/eiserv/easySFTP/issues/327)) ([1cc0f5a](https://github.com/eiserv/easySFTP/commit/1cc0f5a210c7b16b65c114108fd341699f33c696))


### Documentation

* configuration.md exclude section gains the rule list, the ([1cc0f5a](https://github.com/eiserv/easySFTP/commit/1cc0f5a210c7b16b65c114108fd341699f33c696))

## [3.8.5](https://github.com/eiserv/easySFTP/compare/v3.8.4...v3.8.5) (2026-10-11)


### Bug Fixes

* **benchmarks:** name a payload-clamped axis edge for what it is, and sweep past the cut-offs the corpus kept reporting ([#311](https://github.com/eiserv/easySFTP/issues/311)) ([5502513](https://github.com/eiserv/easySFTP/commit/5502513915082fa50f9e1a8b2870517d5de4c490))
* **uploader:** remove a case-folded spelling before the upload, not after ([#326](https://github.com/eiserv/easySFTP/issues/326)) ([b627baf](https://github.com/eiserv/easySFTP/commit/b627bafad1cd0d4d31e3f8ccec80fe4b11b5b868))
* **uploader:** warn before an empty plan deletes in clean or sync ([#325](https://github.com/eiserv/easySFTP/issues/325)) ([ff3192f](https://github.com/eiserv/easySFTP/commit/ff3192fd1eba832688487e6c954867c6bfb57c75)), closes [#317](https://github.com/eiserv/easySFTP/issues/317)


### Documentation

* clarify sync fast path for normalized-mtime builds ([#324](https://github.com/eiserv/easySFTP/issues/324)) ([3f82def](https://github.com/eiserv/easySFTP/commit/3f82defe2def0ed0d1343594cc47cd1959dffb4d))
* **site:** publish the benchmark graphs on a page of their own, and refresh the analysis gallery ([#329](https://github.com/eiserv/easySFTP/issues/329)) ([7e5680e](https://github.com/eiserv/easySFTP/commit/7e5680e696addcef0b246edf201f8158fd8725b1))

## [3.8.4](https://github.com/eiserv/easySFTP/compare/v3.8.3...v3.8.4) (2026-10-08)


### Bug Fixes

* **benchmarks:** stop recording the runner's instance name, un-ignore the gallery by name, keep the tagline inside what the corpus measured ([#310](https://github.com/eiserv/easySFTP/issues/310)) ([af5ec49](https://github.com/eiserv/easySFTP/commit/af5ec49c6fbd85052fcd344a48af771b2d6a3f86)), closes [#245](https://github.com/eiserv/easySFTP/issues/245)
* **config:** accept merge keys and host_key lists, reject silent parser no-ops ([#290](https://github.com/eiserv/easySFTP/issues/290)) ([f2b0629](https://github.com/eiserv/easySFTP/commit/f2b06293c3d20f5aa89d6ea8b0fe2bb3adc82dc7))


### Documentation

* **contributing:** make the local-run example v3-valid and the layout map complete ([#307](https://github.com/eiserv/easySFTP/issues/307)) ([d2da43d](https://github.com/eiserv/easySFTP/commit/d2da43d84e34b636fb970c46fede9bcb1f3be69d)), closes [#232](https://github.com/eiserv/easySFTP/issues/232)

## [3.8.3](https://github.com/eiserv/easySFTP/compare/v3.8.2...v3.8.3) (2026-10-06)


### Bug Fixes

* **autocache:** poll a lock create that Windows denies while the sidecar is delete-pending ([#305](https://github.com/eiserv/easySFTP/issues/305)) ([4bfe293](https://github.com/eiserv/easySFTP/commit/4bfe293b54b56197d9a6e2405cbde8da899f232c))
* **uploader:** honor a watchdog kill during a redial, six reporting cleanups, and a docs-sample guard test ([#298](https://github.com/eiserv/easySFTP/issues/298)) ([39b0f14](https://github.com/eiserv/easySFTP/commit/39b0f1409318a7dee0b1aad6c9f3261e964646c3))
* **uploader:** pipeline file writes at request_concurrency, not one packet per round-trip ([#301](https://github.com/eiserv/easySFTP/issues/301)) ([18dd3d4](https://github.com/eiserv/easySFTP/commit/18dd3d469d26535d672019bc4456e48a98d74a19))

## [3.8.2](https://github.com/eiserv/easySFTP/compare/v3.8.1...v3.8.2) (2026-10-04)


### Bug Fixes

* **config:** refuse two sync deployments into one target ([#296](https://github.com/eiserv/easySFTP/issues/296)) ([5c8eaab](https://github.com/eiserv/easySFTP/commit/5c8eaab95ced367c74253cbace37590372658342))
* **hostkeys:** accept the ssh-keygen -lf lines the quick start tells users to store ([#304](https://github.com/eiserv/easySFTP/issues/304)) ([22cad70](https://github.com/eiserv/easySFTP/commit/22cad70f0e2d8579d203886f9845c29dc807380a))
* **hostkeys:** ask the server for the key types the known-hosts lines pin ([#294](https://github.com/eiserv/easySFTP/issues/294)) ([1513290](https://github.com/eiserv/easySFTP/commit/1513290c2e792dfdccf46af74ad74f8519159967)), closes [#282](https://github.com/eiserv/easySFTP/issues/282)
* **security:** pin the attested source commit for tag refs too ([#299](https://github.com/eiserv/easySFTP/issues/299)) ([e288f18](https://github.com/eiserv/easySFTP/commit/e288f18e1e5200f38657b92b205eb8f5b813d8c8))
* **security:** split the benchmark jobs that measure from the jobs that write ([#300](https://github.com/eiserv/easySFTP/issues/300)) ([2ed0861](https://github.com/eiserv/easySFTP/commit/2ed08618ec2f06957678be0d15e122a1aac01c23))
* **uploader:** bound the whole connect path by advanced.timeout, not just the TCP dial ([#295](https://github.com/eiserv/easySFTP/issues/295)) ([95724ca](https://github.com/eiserv/easySFTP/commit/95724ca84ca30a9a1b6c9a8026efe75ae95a8313))
* **uploader:** count granted connections, not touched pool slots ([#293](https://github.com/eiserv/easySFTP/issues/293)) ([1c1ff58](https://github.com/eiserv/easySFTP/commit/1c1ff589ba2b10346dad23e6bf8a749e92fb6091)), closes [#281](https://github.com/eiserv/easySFTP/issues/281)
* **uploader:** delete the entries a sync type change collides with, before the upload ([#297](https://github.com/eiserv/easySFTP/issues/297)) ([4c8f2c5](https://github.com/eiserv/easySFTP/commit/4c8f2c578e24f0935dfe5d910f8d3d22716a1b09))
* **uploader:** refuse the root of a Windows drive in checkRemoteRoot ([765bd4d](https://github.com/eiserv/easySFTP/commit/765bd4db4401138beea61bb53f188d2cfd05e042)), closes [#285](https://github.com/eiserv/easySFTP/issues/285)
* **uploader:** walk through a source that is a symlink or a junction ([#292](https://github.com/eiserv/easySFTP/issues/292)) ([bd0d409](https://github.com/eiserv/easySFTP/commit/bd0d409944f79f7b409d51204c274e9ecec483ba))


### Documentation

* **autotune:** correct handshake locking explanation ([#291](https://github.com/eiserv/easySFTP/issues/291)) ([13b2a90](https://github.com/eiserv/easySFTP/commit/13b2a90c305269a453ffa8d66cc57a9af0faed51))

## [3.8.1](https://github.com/eiserv/easySFTP/compare/v3.8.0...v3.8.1) (2026-09-07)


### Bug Fixes

* **benchmark:** require three repeats for meaningful matrix MAD ([#271](https://github.com/eiserv/easySFTP/issues/271)) ([519033c](https://github.com/eiserv/easySFTP/commit/519033cdab29e7fa034cfa798df3c839d4eb2014))
* **deps:** update x/crypto to v0.56.0 and Go to 1.26.7 ([#272](https://github.com/eiserv/easySFTP/issues/272)) ([2113772](https://github.com/eiserv/easySFTP/commit/211377205adc244850c9304adb938ebf7c2e25c5))

## [3.8.0](https://github.com/eiserv/easySFTP/compare/v3.7.0...v3.8.0) (2026-08-30)


### Features

* **action:** mask credentials the runner does not mask for us ([#252](https://github.com/eiserv/easySFTP/issues/252)) ([3d233ed](https://github.com/eiserv/easySFTP/commit/3d233edb7c12519d6cf46744ff61dcd9c691693c)), closes [#149](https://github.com/eiserv/easySFTP/issues/149)
* **auth:** support keyboard-interactive passwords ([#268](https://github.com/eiserv/easySFTP/issues/268)) ([2f167a0](https://github.com/eiserv/easySFTP/commit/2f167a080a148e5895ec1182dba576d5e4d1d7bd))
* **security:** verify release binaries against build provenance ([#263](https://github.com/eiserv/easySFTP/issues/263)) ([d57980e](https://github.com/eiserv/easySFTP/commit/d57980e9508ce6a8df661978546a10b88f616e36))
* **ssh:** allow explicit legacy algorithms ([#269](https://github.com/eiserv/easySFTP/issues/269)) ([d54f266](https://github.com/eiserv/easySFTP/commit/d54f2664b6a20fb736284d71a99df60adffdcd4b))


### Bug Fixes

* **action:** bound the release fetch so a stall fails instead of hanging ([#251](https://github.com/eiserv/easySFTP/issues/251)) ([122ad32](https://github.com/eiserv/easySFTP/commit/122ad32b14d02671f78f57175f2311cfbafeed0b)), closes [#236](https://github.com/eiserv/easySFTP/issues/236)
* **autocache:** anchor a record that never held a throughput like any other ([#255](https://github.com/eiserv/easySFTP/issues/255)) ([8683f2c](https://github.com/eiserv/easySFTP/commit/8683f2c795e2a90fe39ebdc8481b5905d83506c6)), closes [#225](https://github.com/eiserv/easySFTP/issues/225)
* **benchmark:** derive the stored settings sentence from the config ([#257](https://github.com/eiserv/easySFTP/issues/257)) ([4395ae2](https://github.com/eiserv/easySFTP/commit/4395ae276f1ca5658b6539e2ef919ff53f55d1bd)), closes [#229](https://github.com/eiserv/easySFTP/issues/229)
* **security:** bind release attestations to SHA pins ([#265](https://github.com/eiserv/easySFTP/issues/265)) ([a0c45e0](https://github.com/eiserv/easySFTP/commit/a0c45e0f783adb0c4aad1f52ef318cfa64dc0484))
* **tuning:** preserve cache evidence across concurrent runs ([#267](https://github.com/eiserv/easySFTP/issues/267)) ([036764b](https://github.com/eiserv/easySFTP/commit/036764b4aac87bbe024f413a1c9db181e1f1f539))
* **uploader:** confine remote-supplied names to the deployment before deleting ([#260](https://github.com/eiserv/easySFTP/issues/260)) ([b1228bb](https://github.com/eiserv/easySFTP/commit/b1228bbc9c72677166178ca7942a343aa824997a)), closes [#223](https://github.com/eiserv/easySFTP/issues/223)
* **uploader:** harden pool retries and cleanup ([#266](https://github.com/eiserv/easySFTP/issues/266)) ([8b84066](https://github.com/eiserv/easySFTP/commit/8b84066c52c7227375cbaa29324a15a1ea6e4edb))
* **uploader:** make safety.max_deletes count directories and cover the run ([#262](https://github.com/eiserv/easySFTP/issues/262)) ([8f78e69](https://github.com/eiserv/easySFTP/commit/8f78e69ed9dfbd55d3f7d18ea6f4a428c44cfeed)), closes [#237](https://github.com/eiserv/easySFTP/issues/237)
* **uploader:** refuse a destructive target that climbs above the login directory ([#254](https://github.com/eiserv/easySFTP/issues/254)) ([154ac45](https://github.com/eiserv/easySFTP/commit/154ac453fac28c4d043cfa626670814130a80b6f)), closes [#222](https://github.com/eiserv/easySFTP/issues/222)
* **uploader:** stop the non-atomic publish from losing the file it replaces ([#256](https://github.com/eiserv/easySFTP/issues/256)) ([e498380](https://github.com/eiserv/easySFTP/commit/e49838025f7f103fcd07b3a698ebbe749def9681)), closes [#242](https://github.com/eiserv/easySFTP/issues/242)
* **uploader:** stop the stall watchdog blocking behind an in-flight redial ([#261](https://github.com/eiserv/easySFTP/issues/261)) ([2b0d579](https://github.com/eiserv/easySFTP/commit/2b0d5794d15c85040487aa2cd3eb4c5f78f89acd)), closes [#224](https://github.com/eiserv/easySFTP/issues/224)


### Performance

* **action:** keep the benchmark corpus out of the action download ([#248](https://github.com/eiserv/easySFTP/issues/248)) ([5111668](https://github.com/eiserv/easySFTP/commit/5111668783853cf945d464d2297e46c57646bac7)), closes [#226](https://github.com/eiserv/easySFTP/issues/226)
* **tuning:** fit the throughput prior to the link that was measured ([#258](https://github.com/eiserv/easySFTP/issues/258)) ([fa61777](https://github.com/eiserv/easySFTP/commit/fa61777124cba89509ad99a0f3ee2f7a48c0a4d8))


### Documentation

* **agents:** make AGENTS.md a pointer instead of a stale second copy ([#250](https://github.com/eiserv/easySFTP/issues/250)) ([f0b1a7b](https://github.com/eiserv/easySFTP/commit/f0b1a7b7454df252118894576eddacc6cba3e537)), closes [#231](https://github.com/eiserv/easySFTP/issues/231)
* **readme:** stop claiming the alternatives are unmaintained ([#249](https://github.com/eiserv/easySFTP/issues/249)) ([057aa8e](https://github.com/eiserv/easySFTP/commit/057aa8e702e4fd815224b81ce6263c5066dfe827)), closes [#234](https://github.com/eiserv/easySFTP/issues/234)

## [3.7.0](https://github.com/eiserv/easySFTP/compare/v3.6.0...v3.7.0) (2026-08-25)


### Features

* **tuning:** remember a measurement between runs, never a decision ([#221](https://github.com/eiserv/easySFTP/issues/221)) ([3369935](https://github.com/eiserv/easySFTP/commit/3369935eeba91c05905e73a1e2bea72c4a074c62)), closes [#212](https://github.com/eiserv/easySFTP/issues/212)
* **uploader:** model workload shape and let auto take a step back ([#216](https://github.com/eiserv/easySFTP/issues/216)) ([77e6a22](https://github.com/eiserv/easySFTP/commit/77e6a22945b4f0d42d4e86d5be2f0af05a9858b5))


### Bug Fixes

* **uploader:** do not read a coarse SFTP status as a refusal ([#219](https://github.com/eiserv/easySFTP/issues/219)) ([6492b98](https://github.com/eiserv/easySFTP/commit/6492b98c47647656e3e6c3f5dbc1127a03b3eda7)), closes [#152](https://github.com/eiserv/easySFTP/issues/152)
* **uploader:** stop counting on a runtime step no transfer can use ([#220](https://github.com/eiserv/easySFTP/issues/220)) ([e778124](https://github.com/eiserv/easySFTP/commit/e778124503b6fcafb5ccdfc34f9091135b431733)), closes [#217](https://github.com/eiserv/easySFTP/issues/217)

## [3.6.0](https://github.com/eiserv/easySFTP/compare/v3.5.0...v3.6.0) (2026-08-21)


### Features

* **benchmark:** add analysis plots for phases, operations, auto and the link ([#204](https://github.com/eiserv/easySFTP/issues/204)) ([359421d](https://github.com/eiserv/easySFTP/commit/359421d2099464439508920f8a99ad46935465a3))
* **uploader:** make auto a real adaptive transport policy ([#211](https://github.com/eiserv/easySFTP/issues/211)) ([ad0e449](https://github.com/eiserv/easySFTP/commit/ad0e4491144d4d75671162899b4e0d737fe48283))


### Performance

* **uploader:** decouple sync hashing from uploads ([#208](https://github.com/eiserv/easySFTP/issues/208)) ([3ba223a](https://github.com/eiserv/easySFTP/commit/3ba223a354e83fca68b393695e49af3910be5ef1))
* **uploader:** parallelize remaining remote phases ([#214](https://github.com/eiserv/easySFTP/issues/214)) ([d6b8bad](https://github.com/eiserv/easySFTP/commit/d6b8bad0e3d5f417df5d846d1d41b4ffd2eb9dac))
* **uploader:** parallelize remote scans and deletes ([#210](https://github.com/eiserv/easySFTP/issues/210)) ([0ad36fd](https://github.com/eiserv/easySFTP/commit/0ad36fd283f7ef5e2ec89f24234576a6d5e26bad))

## [3.5.0](https://github.com/eiserv/easySFTP/compare/v3.4.0...v3.5.0) (2026-08-17)


### Features

* **benchmark:** aggregate in Go, with the jq implementation as the oracle ([#190](https://github.com/eiserv/easySFTP/issues/190)) ([#192](https://github.com/eiserv/easySFTP/issues/192)) ([62ce841](https://github.com/eiserv/easySFTP/commit/62ce841fa2ea8b755239a7066c758deb2922bb84))
* **benchmark:** measure and store in Go only, add optional analysis ([#190](https://github.com/eiserv/easySFTP/issues/190)) ([#196](https://github.com/eiserv/easySFTP/issues/196)) ([6111881](https://github.com/eiserv/easySFTP/commit/6111881ed2876ec50696a889b83b3a0dd54e5b54))
* **benchmark:** measure, sweep and store in Go ([#190](https://github.com/eiserv/easySFTP/issues/190)) ([#194](https://github.com/eiserv/easySFTP/issues/194)) ([5d98313](https://github.com/eiserv/easySFTP/commit/5d98313b1e6c71c66f6888a368de1cf6b8850b67))


### Bug Fixes

* **benchmark:** restore stored result artifacts ([#198](https://github.com/eiserv/easySFTP/issues/198)) ([7565929](https://github.com/eiserv/easySFTP/commit/756592943333f7bed533b5fc5774abff5386e81d))
* **uploader:** do not retry permanent SFTP status codes ([#202](https://github.com/eiserv/easySFTP/issues/202)) ([8e9ec63](https://github.com/eiserv/easySFTP/commit/8e9ec63c58db154a30240a0e23aeea88525a61be))
* **uploader:** fall back when a server lacks posix-rename ([#203](https://github.com/eiserv/easySFTP/issues/203)) ([b4a6eac](https://github.com/eiserv/easySFTP/commit/b4a6eac7e5684ad5f86b5760c19c4413c3f6e25c)), closes [#152](https://github.com/eiserv/easySFTP/issues/152)
* **uploader:** keep the full plan out of sync's stale-temp sweep ([#201](https://github.com/eiserv/easySFTP/issues/201)) ([9a940d6](https://github.com/eiserv/easySFTP/commit/9a940d6e94a3bdd1d1c8b999b05a8a4daffd6e5b)), closes [#186](https://github.com/eiserv/easySFTP/issues/186)


### Documentation

* publish providers guide on docs site ([#199](https://github.com/eiserv/easySFTP/issues/199)) ([d3d042d](https://github.com/eiserv/easySFTP/commit/d3d042ddef56eb16e4c768eb1ccf8b3bbbb6c8fc))

## [3.4.0](https://github.com/eiserv/easySFTP/compare/v3.3.2...v3.4.0) (2026-07-31)


### Features

* **benchmark:** keep per-cell metrics and add a canary cell ([#184](https://github.com/eiserv/easySFTP/issues/184)) ([#187](https://github.com/eiserv/easySFTP/issues/187)) ([4708dc9](https://github.com/eiserv/easySFTP/commit/4708dc9e25f4663beda09d0eea564ab78eef293e))
* **benchmark:** keep the delete sweep that already runs ([#184](https://github.com/eiserv/easySFTP/issues/184)) ([#189](https://github.com/eiserv/easySFTP/issues/189)) ([5b23cba](https://github.com/eiserv/easySFTP/commit/5b23cbaf857188c3dd45dd3257dee610d71f2d84))
* **benchmark:** measure the deploys that actually happen ([#184](https://github.com/eiserv/easySFTP/issues/184)) ([#188](https://github.com/eiserv/easySFTP/issues/188)) ([f147d42](https://github.com/eiserv/easySFTP/commit/f147d42ac7452d7f9ea4314ae773cc2947a40e0c))
* **benchmark:** phase and process metrics, connections/concurrency matrix ([#181](https://github.com/eiserv/easySFTP/issues/181)) ([f938e96](https://github.com/eiserv/easySFTP/commit/f938e963707e9339f9ea3ff2718c718d84213e50))
* **benchmark:** record and control the link profile ([#184](https://github.com/eiserv/easySFTP/issues/184)) ([#185](https://github.com/eiserv/easySFTP/issues/185)) ([5b991f0](https://github.com/eiserv/easySFTP/commit/5b991f0553a737ddd955bbe3ff4e380ecd7de0dd))
* **benchmark:** sweep the axes that move, and score what auto picks ([#184](https://github.com/eiserv/easySFTP/issues/184)) ([#191](https://github.com/eiserv/easySFTP/issues/191)) ([223cdd9](https://github.com/eiserv/easySFTP/commit/223cdd9a6c9e15339e0253a46c87dd6712afc485))
* **uploader:** optional connection pool for parallel uploads ([#179](https://github.com/eiserv/easySFTP/issues/179)) ([c21cca9](https://github.com/eiserv/easySFTP/commit/c21cca92a3f92bf4ebc4b46f3d16862cbd78b3f1))


### Bug Fixes

* store nanosecond mtimes in the sync manifest so same-second edits deploy ([#182](https://github.com/eiserv/easySFTP/issues/182)) ([5f4e1a0](https://github.com/eiserv/easySFTP/commit/5f4e1a0d310eae898c7272de2fa48e26c0ad2f1f)), closes [#162](https://github.com/eiserv/easySFTP/issues/162)
* sweep stale temp files left behind by a killed run ([#183](https://github.com/eiserv/easySFTP/issues/183)) ([924a789](https://github.com/eiserv/easySFTP/commit/924a789ce5a78e97860e6086152776f12ef53b9a))


### Documentation

* removed routine-sessions from CLAUDE.md ([989c791](https://github.com/eiserv/easySFTP/commit/989c791cd7dca7172055ffbfeed2e6bcd34c1cfb))

## [3.3.2](https://github.com/eiserv/easySFTP/compare/v3.3.1...v3.3.2) (2026-07-27)


### Bug Fixes

* **benchmarks:** stop using the jq keyword "label" as a variable ([#176](https://github.com/eiserv/easySFTP/issues/176)) ([17b57ef](https://github.com/eiserv/easySFTP/commit/17b57efabfebcecde85e650037bc9425eb57a12d))

## [3.3.1](https://github.com/eiserv/easySFTP/compare/v3.3.0...v3.3.1) (2026-07-27)


### Bug Fixes

* **ci:** call the release benchmark from the release workflow ([#173](https://github.com/eiserv/easySFTP/issues/173)) ([f43da6c](https://github.com/eiserv/easySFTP/commit/f43da6c7a207822afe4595aa9567e371a81ae751))

## [3.3.0](https://github.com/eiserv/easySFTP/compare/v3.2.2...v3.3.0) (2026-07-27)


### Features

* manually triggered SFTP benchmark workflow ([#170](https://github.com/eiserv/easySFTP/issues/170)) ([cceade3](https://github.com/eiserv/easySFTP/commit/cceade31348b2f5410ddef971459340821dfb7af))

## [3.2.2](https://github.com/eiserv/easySFTP/compare/v3.2.1...v3.2.2) (2026-07-26)


### Bug Fixes

* name the real config key when the delete guard aborts a run ([#144](https://github.com/eiserv/easySFTP/issues/144)) ([2e8aef3](https://github.com/eiserv/easySFTP/commit/2e8aef3c2556c570074e18344475c6e07a0b66f5))

## [3.2.1](https://github.com/eiserv/easySFTP/compare/v3.2.0...v3.2.1) (2026-07-26)


### Documentation

* issue forms and a PR template ([#139](https://github.com/eiserv/easySFTP/issues/139)) ([2861aa0](https://github.com/eiserv/easySFTP/commit/2861aa018f0a06439832a391856ce4648a97efe9))
* migration guide from Dylan700/sftp-upload-action ([#141](https://github.com/eiserv/easySFTP/issues/141)) ([611344f](https://github.com/eiserv/easySFTP/commit/611344f0f7deab7cda7390f32fd2fc646819f8fa))
* provider notes with a self-service discovery section ([#143](https://github.com/eiserv/easySFTP/issues/143)) ([5d1b7d4](https://github.com/eiserv/easySFTP/commit/5d1b7d42de47a709f3881c34334dbd3075f2eb19))

## [3.2.0](https://github.com/eiserv/easySFTP/compare/v3.1.0...v3.2.0) (2026-07-26)


### Features

* settable file-mode, dir-mode and preserve-times inline ([#136](https://github.com/eiserv/easySFTP/issues/136)) ([5187a44](https://github.com/eiserv/easySFTP/commit/5187a44dba5627f8ee2ba27cc918258d636e642c)), closes [#133](https://github.com/eiserv/easySFTP/issues/133)

## [3.1.0](https://github.com/eiserv/easySFTP/compare/v3.0.0...v3.1.0) (2026-07-26)


### Features

* human-readable sizes in the job summary and final log line ([#129](https://github.com/eiserv/easySFTP/issues/129)) ([f1b62af](https://github.com/eiserv/easySFTP/commit/f1b62af8c1c31f26f72d527d432145473770ab66)), closes [#16](https://github.com/eiserv/easySFTP/issues/16)


### Bug Fixes

* scope SETSTAT warn-once messages to the deployment, not the run ([#128](https://github.com/eiserv/easySFTP/issues/128)) ([96e0b0e](https://github.com/eiserv/easySFTP/commit/96e0b0e362224e7fb24a3a79c2975bdbc0dd902c)), closes [#121](https://github.com/eiserv/easySFTP/issues/121)


### Documentation

* bump actions/checkout to v7 in examples ([#127](https://github.com/eiserv/easySFTP/issues/127)) ([e8f82d2](https://github.com/eiserv/easySFTP/commit/e8f82d287e170949a1e56fa7f73d740d9b16870b))
* note that Windows runners have no local permission bits to mirror ([#132](https://github.com/eiserv/easySFTP/issues/132)) ([5c7c602](https://github.com/eiserv/easySFTP/commit/5c7c60249cea003f5f97411ba540e2ace8ec9b2d)), closes [#109](https://github.com/eiserv/easySFTP/issues/109)
* refresh CLAUDE.md for the v3 configuration model ([#135](https://github.com/eiserv/easySFTP/issues/135)) ([013b737](https://github.com/eiserv/easySFTP/commit/013b7378d6e8f69742c8e4f544286881438bf89f))
* Revise CHANGELOG for v3 configuration updates ([cae9255](https://github.com/eiserv/easySFTP/commit/cae92554131f388530bdf6c1df079e9893fbe898))

## [3.0.0](https://github.com/eiserv/easySFTP/compare/v2.2.2...v3.0.0) (2026-07-23)


### ⚠ BREAKING CHANGES

- server was renamed to host, uploads was replaced by source + target, strategy is now mode, ignore is now exclude, host-key-fingerprint is now host-key, config-file is now config.
- Multiple upload mappings require a config file; inline mode supports exactly one deployment.
- All advanced/tuning inputs (concurrency, retries, timeout, stall-timeout, sftp-request-concurrency, sync-fast-path, skip-unchanged, manifest-name, dir-mode, file-mode, preserve-times, max-deletes) moved into the config file.
- All proxy/bastion connection inputs moved into the config file (connection.proxy); only the proxy credentials remain inputs.
- The config file format changed: version: 3, connection settings live in the file, and targets became named deployments.
- Host key verification is required. A run without host-key / known-hosts fails unless allow-any-host-key: true is set explicitly (v2 printed a warning and accepted any key).
- build-mode was removed; the build mode is selected automatically from the action ref (release tags download the verified prebuilt binary, development refs build from source).
- The default log no longer prints one line per file; per-file output moved to log-level: verbose (see [Logging changes](https://eiserv.github.io/easySFTP/docs.html#migration-v3/logging-changes)).
- The delete tombstone input from v1 was finally removed.

### Features

* v3 configuration model (inline vs config file, no mixed mode) ([#124](https://github.com/eiserv/easySFTP/issues/124)) ([2887530](https://github.com/eiserv/easySFTP/commit/2887530782498233207a4d54ec445ecc75b86e37)), closes [#123](https://github.com/eiserv/easySFTP/issues/123)

## [2.2.2](https://github.com/eiserv/easySFTP/compare/v2.2.1...v2.2.2) (2026-07-23)


### Bug Fixes

* **sync:** write the recovery manifest after a stall-timeout failure ([#118](https://github.com/eiserv/easySFTP/issues/118)) ([591685a](https://github.com/eiserv/easySFTP/commit/591685a90e958f80540f9c4281bd43b8fd45e693))

## [2.2.1](https://github.com/eiserv/easySFTP/compare/v2.2.0...v2.2.1) (2026-07-22)


### Bug Fixes

* **gha:** sanitize Infof lines against workflow-command spoofing ([#112](https://github.com/eiserv/easySFTP/issues/112)) ([70de96e](https://github.com/eiserv/easySFTP/commit/70de96eb13e052c79ea0d43e4d48f168027c3d13)), closes [#105](https://github.com/eiserv/easySFTP/issues/105)
* **uploader:** cover deletes, scans and manifest writes with reconnect and stall-timeout ([#113](https://github.com/eiserv/easySFTP/issues/113)) ([b26ab56](https://github.com/eiserv/easySFTP/commit/b26ab5683e057b5dd4ce01bcb14d44865c52441b))
* warn when opening the sync manifest fails ([#116](https://github.com/eiserv/easySFTP/issues/116)) ([8b7c7bf](https://github.com/eiserv/easySFTP/commit/8b7c7bf114bac3dc306740143412c8bb3cd1a2d8))

## [2.2.0](https://github.com/eiserv/easySFTP/compare/v2.1.0...v2.2.0) (2026-07-20)


### Features

* **connect:** retry the initial connection with backoff ([#94](https://github.com/eiserv/easySFTP/issues/94)) ([7f6e12a](https://github.com/eiserv/easySFTP/commit/7f6e12a4d6b95bd01aa0a6a5895ab9d88cae5dff)), closes [#12](https://github.com/eiserv/easySFTP/issues/12)
* **connect:** support connecting through a jump host (ProxyJump) ([#99](https://github.com/eiserv/easySFTP/issues/99)) ([06ce063](https://github.com/eiserv/easySFTP/commit/06ce06368623f045e743eb0a907769a5ebb6cdaa))
* **log:** add a log-level input (quiet/normal/verbose) ([#96](https://github.com/eiserv/easySFTP/issues/96)) ([8972a4c](https://github.com/eiserv/easySFTP/commit/8972a4ce084428f07f60e3b364ccd11623385e15)), closes [#17](https://github.com/eiserv/easySFTP/issues/17)
* **sync:** document the public manifest and add a manifest-name input ([#97](https://github.com/eiserv/easySFTP/issues/97)) ([e5f880c](https://github.com/eiserv/easySFTP/commit/e5f880ce3a9004219274382e12216e98a12bf498)), closes [#44](https://github.com/eiserv/easySFTP/issues/44)
* **upload:** optional preserve-times keeps local mtimes on uploaded files ([#95](https://github.com/eiserv/easySFTP/issues/95)) ([3b5c903](https://github.com/eiserv/easySFTP/commit/3b5c903460f24e7e0d520a50904c7ad0559a2b59)), closes [#19](https://github.com/eiserv/easySFTP/issues/19)


### Bug Fixes

* deleted "written in go" to get under 125 chars ([21777bb](https://github.com/eiserv/easySFTP/commit/21777bb074950c83c71bb094dec4313542274b84))


### Performance

* **plan:** prune ignored directories during the local walk ([#93](https://github.com/eiserv/easySFTP/issues/93)) ([3bb45ac](https://github.com/eiserv/easySFTP/commit/3bb45acaf0643cb09fecc1592519d2488d2fab80)), closes [#9](https://github.com/eiserv/easySFTP/issues/9)

## [2.1.0](https://github.com/eiserv/easySFTP/compare/v2.0.1...v2.1.0) (2026-07-19)


### Features

* accept OpenSSH known_hosts entries via a new known-hosts input ([#88](https://github.com/eiserv/easySFTP/issues/88)) ([bf9d5d7](https://github.com/eiserv/easySFTP/commit/bf9d5d7edd5434c000dec50594c336b125a38c5a)), closes [#7](https://github.com/eiserv/easySFTP/issues/7)
* add stall-timeout to fail fast when transfers stop progressing ([#89](https://github.com/eiserv/easySFTP/issues/89)) ([08359e8](https://github.com/eiserv/easySFTP/commit/08359e8031cf8f8edb89747c86e2f81eac2e739f)), closes [#45](https://github.com/eiserv/easySFTP/issues/45)
* added github pages site ([7031633](https://github.com/eiserv/easySFTP/commit/7031633ba51aae8e3cf2ab40121baed23d58ae0e))
* **overlay:** opt-in skip-unchanged skips same-size remote files ([#87](https://github.com/eiserv/easySFTP/issues/87)) ([8986191](https://github.com/eiserv/easySFTP/commit/89861912b8aa3fe7e6da3e783daddbe07834c622)), closes [#24](https://github.com/eiserv/easySFTP/issues/24)
* reconnect when the SSH connection drops mid-run ([#90](https://github.com/eiserv/easySFTP/issues/90)) ([66a780b](https://github.com/eiserv/easySFTP/commit/66a780b50f0b105ad68224c596cb13512a6934bd)), closes [#43](https://github.com/eiserv/easySFTP/issues/43)
* **sync:** persist a merged manifest when a run fails partway ([#86](https://github.com/eiserv/easySFTP/issues/86)) ([6a6a90d](https://github.com/eiserv/easySFTP/commit/6a6a90d1ed4ace19b99df55f28b6519a7f6dc231)), closes [#47](https://github.com/eiserv/easySFTP/issues/47)


### Bug Fixes

* renamed the self-test fixture dir to selftest-site/ in .github/workflows/ci.yml ([9619df7](https://github.com/eiserv/easySFTP/commit/9619df7d1f2516d82b9f90773eea7f958c358f1b))


### Performance

* **sync:** derive remote directories from the actual upload set ([#85](https://github.com/eiserv/easySFTP/issues/85)) ([37bc54d](https://github.com/eiserv/easySFTP/commit/37bc54d53fa337aca81dec8de3c590106f261120)), closes [#69](https://github.com/eiserv/easySFTP/issues/69)

## [2.0.1](https://github.com/eiserv/easySFTP/compare/v2.0.0...v2.0.1) (2026-07-19)


### Bug Fixes

* drop the unused and miscounting Stats.DirsCreated field ([#76](https://github.com/eiserv/easySFTP/issues/76)) ([39e8239](https://github.com/eiserv/easySFTP/commit/39e8239d89f8b6810e1780c35cec744345f6ffe4))
* reject negative timeout, document 0 as no-timeout escape hatch ([#74](https://github.com/eiserv/easySFTP/issues/74)) ([c318fb9](https://github.com/eiserv/easySFTP/commit/c318fb90821a887bbf3f7631287c39a590ee7857))
* report planned bytes in dry-run instead of always 0 ([#75](https://github.com/eiserv/easySFTP/issues/75)) ([74b00f0](https://github.com/eiserv/easySFTP/commit/74b00f0d8c0426fe3c03359c0d0ab8f2b5cef554))
* stop rejecting config-file runs over the max-deletes input default ([e7345a4](https://github.com/eiserv/easySFTP/commit/e7345a4925951c617da776b95de943a7875ae874))
* stop rejecting config-file runs over the max-deletes input default ([781426b](https://github.com/eiserv/easySFTP/commit/781426bcfc8ab9b229e6cead77a26dcc48d74ff4)), closes [#62](https://github.com/eiserv/easySFTP/issues/62)


### Documentation

* add missing punctuation in troubleshooting auth section ([#78](https://github.com/eiserv/easySFTP/issues/78)) ([eaead21](https://github.com/eiserv/easySFTP/commit/eaead21a95462cd4512e7cb50ee12f0537956135))
* recommend [@v2](https://github.com/v2) in README and doc snippets ([#81](https://github.com/eiserv/easySFTP/issues/81)) ([b0919a8](https://github.com/eiserv/easySFTP/commit/b0919a808296a98f1ea1eeefa01f3fc467e98aea))

## [2.0.0](https://github.com/eiserv/easySFTP/compare/v1.2.2...v2.0.0) (2026-07-19)


### ⚠ BREAKING CHANGES

* the 'delete' input was removed — use 'strategy: clean'.

### Features

* add dir-mode/file-mode inputs for remote permission control ([d542f2f](https://github.com/eiserv/easySFTP/commit/d542f2f535cdc3ee177ad22d65ea4e6d78de1f05))
* add dir-mode/file-mode inputs for remote permission control ([ab3239d](https://github.com/eiserv/easySFTP/commit/ab3239d62a623cc95353589292203b193c9c17dc)), closes [#48](https://github.com/eiserv/easySFTP/issues/48)
* add max-deletes input for the delete safety guard ([6ffd531](https://github.com/eiserv/easySFTP/commit/6ffd5315d9d3095a0754a09238536dc3e5326a52))
* add max-deletes input for the delete safety guard ([46ab007](https://github.com/eiserv/easySFTP/commit/46ab007f6178edd14ff0073cd6e87093a5309b9e)), closes [#49](https://github.com/eiserv/easySFTP/issues/49)
* add per-target breakdown to the job summary for multi-target deploys ([3e41a47](https://github.com/eiserv/easySFTP/commit/3e41a47526aafacc97f0f1b97c8f296535d010a2))
* add per-target breakdown to the job summary for multi-target deploys ([ed78340](https://github.com/eiserv/easySFTP/commit/ed78340d4f5c1cedb85763ebb6c109bbb0295586)), closes [#18](https://github.com/eiserv/easySFTP/issues/18)
* make per-file SFTP request concurrency configurable, lower default to 16 ([992e980](https://github.com/eiserv/easySFTP/commit/992e980634ababf64f2f3888f048e9fb9fe5cbee)), closes [#29](https://github.com/eiserv/easySFTP/issues/29)
* make SFTP per-file request concurrency configurable, lower default to 16 ([b6b2c35](https://github.com/eiserv/easySFTP/commit/b6b2c35a99a9a13445455251a434501675955d29))
* remove the 'delete' input in favor of 'strategy: clean' ([52eef32](https://github.com/eiserv/easySFTP/commit/52eef323a79e773df19c7851a1fd3998d07c6860)), closes [#50](https://github.com/eiserv/easySFTP/issues/50)
* send SSH keepalives to survive idle-timeout firewalls ([5c5f48f](https://github.com/eiserv/easySFTP/commit/5c5f48fbfb10fb07de9e9cd41f9e900d653ea887))
* send SSH keepalives to survive idle-timeout firewalls ([5232471](https://github.com/eiserv/easySFTP/commit/523247153fab369713804b11cb4ca817084b6ad9)), closes [#13](https://github.com/eiserv/easySFTP/issues/13)
* **sync:** add opt-in sync-fast-path to skip re-hashing unchanged files ([458b065](https://github.com/eiserv/easySFTP/commit/458b06557dc04d1c864acbd89761ad15bb829890))
* **sync:** add opt-in sync-fast-path to skip re-hashing unchanged files ([3c66e40](https://github.com/eiserv/easySFTP/commit/3c66e40d75802489a0255a4c6226976a6ea38c23))
* warn once per target when non-regular files are skipped ([b4e6c0c](https://github.com/eiserv/easySFTP/commit/b4e6c0c368ff4141b6df1d25de34ca5614484a17))
* warn once per target when non-regular files are skipped ([664a1a0](https://github.com/eiserv/easySFTP/commit/664a1a08160144f8e0b6cfc56af302e3b9f23a1b)), closes [#15](https://github.com/eiserv/easySFTP/issues/15)


### Bug Fixes

* **gha:** use file-based heredoc syntax for $GITHUB_OUTPUT ([625ecd5](https://github.com/eiserv/easySFTP/commit/625ecd59ea9d637c9e64d5d94108670a6d77e605))
* **gha:** use file-based heredoc syntax for $GITHUB_OUTPUT instead of workflow-command escaping ([d706c8a](https://github.com/eiserv/easySFTP/commit/d706c8ae300637ed45233924616f01c4d1a3b8e1)), closes [#46](https://github.com/eiserv/easySFTP/issues/46)
* make upload temp filenames collision-proof ([6e81dac](https://github.com/eiserv/easySFTP/commit/6e81dac9fc4252e1940964f3a58505c9ffe9d0bb))
* make upload temp filenames collision-proof ([e7ce65f](https://github.com/eiserv/easySFTP/commit/e7ce65fe21f5d689209e670bd7005ea7a9674ce4)), closes [#42](https://github.com/eiserv/easySFTP/issues/42)


### Documentation

* added CLAUDE.md ([0aa2ddf](https://github.com/eiserv/easySFTP/commit/0aa2ddf9a2739a52eaf7749c4d77130ca83277cf))
* fix grammar in README sync strategy description ([6bf7456](https://github.com/eiserv/easySFTP/commit/6bf7456ae461e48073d4df181410e26b77282d06))

## [1.2.2](https://github.com/eiserv/easySFTP/compare/v1.2.1...v1.2.2) (2026-07-15)


### Bug Fixes

* inject version into release binaries ([375a585](https://github.com/eiserv/easySFTP/commit/375a5854e1a3d0269b6aec42f2c721e44978b945))
* log build version and revision at startup ([a8d1879](https://github.com/eiserv/easySFTP/commit/a8d1879706fed67a899d4dc46948df6384d455de))
* log build version and revision at startup ([38b45ef](https://github.com/eiserv/easySFTP/commit/38b45ef8fb107d8c4a8bc1252fbe09a32e1a719f))
* report partial progress on failed runs ([d1f35b4](https://github.com/eiserv/easySFTP/commit/d1f35b4908b3fb67be7171357bf7ad05544eba13))
* report partial progress on failed runs ([d3f6861](https://github.com/eiserv/easySFTP/commit/d3f6861191b5262b9eec560fa0f16006da9a3182))


### Performance

* create only leaf remote directories to cut round-trips ([8dc5dfb](https://github.com/eiserv/easySFTP/commit/8dc5dfbe81f7da0a46b9cf88d4e8d62beaecbd0e))
* create only leaf remote directories to cut round-trips ([753688c](https://github.com/eiserv/easySFTP/commit/753688c4d31897996b2ef4fcbab859a5b060d74c))
* hash sync files through a bounded worker pool ([1f9cb84](https://github.com/eiserv/easySFTP/commit/1f9cb846939eccb49dc867a2e75e511d7d438898))
* hash sync files through a bounded worker pool ([301ba03](https://github.com/eiserv/easySFTP/commit/301ba03db1748a2aeedfc839ba8171adec2d40f6))

## [1.2.1](https://github.com/eiserv/easySFTP/compare/v1.2.0...v1.2.1) (2026-07-14)


### Bug Fixes

* **ci:** derive the prebuilt test ref from .easysftp-version ([9554ccf](https://github.com/eiserv/easySFTP/commit/9554ccf58112e1e5c231f4adf8ae04521285188b))
* **ci:** derive the prebuilt test ref from .easysftp-version ([416767a](https://github.com/eiserv/easySFTP/commit/416767a8b87ec08ff792a1968ded693fe6dc312a))

## [1.2.0](https://github.com/eiserv/easySFTP/compare/v1.1.0...v1.2.0) (2026-07-14)


### Features

* add build-mode input and enhance prebuilt mode documentation ([67873f5](https://github.com/eiserv/easySFTP/commit/67873f5bdfc636d7e4ddc474a95dde6f89f266d1))


### Bug Fixes

* **ci:** keep version file LF and run prepare-action.sh via bash ([d3dc3a2](https://github.com/eiserv/easySFTP/commit/d3dc3a27ffff4799f25547e4655f4962aa1deb51))


### Performance

* use prebuilt binaries by default ([e390319](https://github.com/eiserv/easySFTP/commit/e390319b4016287f0246ff9bce5e7fce62ae2232))

## [1.1.0](https://github.com/eiserv/easySFTP/compare/v1.0.0...v1.1.0) (2026-07-14)


### Features

* enhance configuration management with YAML support ([60e8655](https://github.com/eiserv/easySFTP/commit/60e8655048af799553a81ec1677baf5a7b1ffae9))
* enhance file upload with atomic rename and error handling ([9669ad0](https://github.com/eiserv/easySFTP/commit/9669ad005fccdf80e0f7f489e436d4fb863b1d1e))


### Bug Fixes

* fail fast on remote file directory conflicts ([7ce964c](https://github.com/eiserv/easySFTP/commit/7ce964cb793f9c1551b6461c92e81df7341abdf1))
* fail fast on remote file directory conflicts ([e01657f](https://github.com/eiserv/easySFTP/commit/e01657f3b5971b92737063780bf8670a3ff89736))
* fix error message formatting in uploader test ([215fefc](https://github.com/eiserv/easySFTP/commit/215fefc8cd5e94ba3aac9204490a8abea0a9d268))


### Documentation

* drop em-dashes, move motivation up and add comparison matrix ([c819b55](https://github.com/eiserv/easySFTP/commit/c819b55f153c25aee0dc34516c487be3d16a1e4f))
* restructure documentation into docs/, add CONTRIBUTING and CODE_OF_CONDUCT ([3255553](https://github.com/eiserv/easySFTP/commit/32555538186c1ac0a72cb926d742be2410210ad8))
* restructure documentation into docs/, add CONTRIBUTING and CODE_OF_CONDUCT ([ae300f5](https://github.com/eiserv/easySFTP/commit/ae300f5ba788d8842d292e5adc625158de87a0b0))

## [1.0.0] - 2026-07-13

### Added

- Initial release
- Recursive directory and single-file uploads via `local => remote` mappings
- Password and private-key authentication (with optional passphrase)
- Optional host key pinning via SHA256 fingerprint
- Gitignore-style exclude patterns (`ignore` input and `ignore-from` file)
- Delete mode for clean deploys
- Dry-run mode
- Parallel uploads (`concurrency`) and per-file retries with backoff (`retries`)
- Step outputs (`files-uploaded`, `files-deleted`, `bytes-uploaded`, `duration-ms`) and a job summary
- Support for Linux, macOS and Windows runners

[1.0.0]: https://github.com/eiserv/easySFTP/releases/tag/v1.0.0
