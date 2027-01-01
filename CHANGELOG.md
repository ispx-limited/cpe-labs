# Changelog

## [0.25.1](https://github.com/ispx-limited/cpe-labs/compare/v0.25.0...v0.25.1) (2027-01-01)


### Fixed

* **openwrt:** an app on the gateway's own network starts ([#144](https://github.com/ispx-limited/cpe-labs/issues/144)) ([1430206](https://github.com/ispx-limited/cpe-labs/commit/14302064a65e5decf512a6d4dbc564282e0c5ba0))

## [0.25.0](https://github.com/ispx-limited/cpe-labs/compare/v0.24.0...v0.25.0) (2026-12-27)


### Added

* **cpe-sim:** a simulated CPE costs a third of the memory it did, and --pprof-addr profiles a running fleet ([#70](https://github.com/ispx-limited/cpe-labs/issues/70)) ([a2fa58f](https://github.com/ispx-limited/cpe-labs/commit/a2fa58f2a0c32ec9a7bb4a6c4910045dc9b78d4a))

## [0.24.0](https://github.com/ispx-limited/cpe-labs/compare/v0.23.0...v0.24.0) (2026-12-27)


### Added

* **harness:** a gateway whose Wi-Fi is read through its chipset's tools ([#139](https://github.com/ispx-limited/cpe-labs/issues/139)) ([ae2316b](https://github.com/ispx-limited/cpe-labs/commit/ae2316bfbca8922a1d243a551438d71516b04a37))


### Fixed

* **profiles:** the Wi-Fi analytics profile's clients have whole MAC addresses ([#140](https://github.com/ispx-limited/cpe-labs/issues/140)) ([c965b8d](https://github.com/ispx-limited/cpe-labs/commit/c965b8d8a4fbbcf3b0335dabc68cd9ecc9793500))

## [0.23.0](https://github.com/ispx-limited/cpe-labs/compare/v0.22.0...v0.23.0) (2026-12-23)


### Added

* **profiles:** channel airtime is busiest where networks sit ([#137](https://github.com/ispx-limited/cpe-labs/issues/137)) ([de339eb](https://github.com/ispx-limited/cpe-labs/commit/de339eb92303f5d87510437955f569a447427dd4))

## [0.22.0](https://github.com/ispx-limited/cpe-labs/compare/v0.21.0...v0.22.0) (2026-12-23)


### Added

* **profiles:** each home's channel scan hears its own neighbours ([#135](https://github.com/ispx-limited/cpe-labs/issues/135)) ([7113dab](https://github.com/ispx-limited/cpe-labs/commit/7113dab947a0d7e8531e946d859786a3cf3f2b07))

## [0.21.0](https://github.com/ispx-limited/cpe-labs/compare/v0.20.2...v0.21.0) (2026-12-22)


### Added

* **profiles:** a Wi-Fi analytics gateway profile and a fleet that behaves like homes, with no ACS needed ([#129](https://github.com/ispx-limited/cpe-labs/issues/129)) ([3b7bf07](https://github.com/ispx-limited/cpe-labs/commit/3b7bf0785d27f986ddfb5fe495b447aa58d40f96))

## [0.20.2](https://github.com/ispx-limited/cpe-labs/compare/v0.20.1...v0.20.2) (2026-12-22)


### Fixed

* **rdkb:** apps can block devices through parental control, and get time to stop ([#132](https://github.com/ispx-limited/cpe-labs/issues/132)) ([2b3bf39](https://github.com/ispx-limited/cpe-labs/commit/2b3bf39700222572a36310d0c497c7b2c36f096d))

## [0.20.1](https://github.com/ispx-limited/cpe-labs/compare/v0.20.0...v0.20.1) (2026-12-22)


### Fixed

* **openwrt:** an app installed with settings starts, and access control schedules reach the firewall ([#130](https://github.com/ispx-limited/cpe-labs/issues/130)) ([0796b14](https://github.com/ispx-limited/cpe-labs/commit/0796b14ef77f6ae96961be150a77e591255a15c0))

## [0.20.0](https://github.com/ispx-limited/cpe-labs/compare/v0.19.0...v0.20.0) (2026-12-22)


### Added

* **prplos:** apps can use PacketInterception, and the harness boots and installs on a loaded host ([#126](https://github.com/ispx-limited/cpe-labs/issues/126)) ([69d8682](https://github.com/ispx-limited/cpe-labs/commit/69d86823319faf8c3e020cd38ecf12cf081935bd))


### Fixed

* **rdkb:** dsm answers Update() and takes an environment's path, and a refused parental control row is rolled back ([#127](https://github.com/ispx-limited/cpe-labs/issues/127)) ([456d8dc](https://github.com/ispx-limited/cpe-labs/commit/456d8dc17275deedb9f1698b591dd1b3a6795de9))

## [0.19.0](https://github.com/ispx-limited/cpe-labs/compare/v0.18.0...v0.19.0) (2026-12-22)


### Added

* **cwmp:** an XMPP client answers connection requests over a session the ACS configures (TR-069 Annex K) ([#120](https://github.com/ispx-limited/cpe-labs/issues/120)) ([573b957](https://github.com/ispx-limited/cpe-labs/commit/573b957509c08248d779c4de5ae5d46f8d49e250))
* **harness:** OpenWrt apps can open an unprivileged ping socket ([#116](https://github.com/ispx-limited/cpe-labs/issues/116)) ([1d904cb](https://github.com/ispx-limited/cpe-labs/commit/1d904cbec6a734218f4ab9be848970dedbabbd79))
* **openwrt:** the network data model, a device in the home, and apps that stop cleanly ([#125](https://github.com/ispx-limited/cpe-labs/issues/125)) ([74ea718](https://github.com/ispx-limited/cpe-labs/commit/74ea718f5730e6a0612813bb89e10ee554c59a05))
* **paramtree:** profiles declare xsd:unsignedLong and xsd:hexBinary leaves ([#122](https://github.com/ispx-limited/cpe-labs/issues/122)) ([a0aa04d](https://github.com/ispx-limited/cpe-labs/commit/a0aa04dce598028812a9885bf3a2213573c4c91e))
* **rdkb:** a device in the home, and apps that reach the network and the home's DNS ([#124](https://github.com/ispx-limited/cpe-labs/issues/124)) ([f4dd17c](https://github.com/ispx-limited/cpe-labs/commit/f4dd17cf646bcedafb4127ca6eb3d28d6db3b09c))
* **sim:** a local control API changes device state without the ACS ([#118](https://github.com/ispx-limited/cpe-labs/issues/118)) ([f94048f](https://github.com/ispx-limited/cpe-labs/commit/f94048fd3b9e884debf9a3a83fad155c67eb073c))


### Fixed

* **cwmp:** the STUN client starts when the ACS enables it ([#119](https://github.com/ispx-limited/cpe-labs/issues/119)) ([1fdf5c5](https://github.com/ispx-limited/cpe-labs/commit/1fdf5c52e35d8c8d80a5aa987690d1a7ab1a7cb9))
* **harness:** apply the swmodd uninstall patch in the OpenWrt build ([#115](https://github.com/ispx-limited/cpe-labs/issues/115)) ([66aaaac](https://github.com/ispx-limited/cpe-labs/commit/66aaaacbf0bb0b41d69951eacec3f3f078c95916))
* **harness:** the icwmp NAT harness reaches its ACS again ([#117](https://github.com/ispx-limited/cpe-labs/issues/117)) ([77772dd](https://github.com/ispx-limited/cpe-labs/commit/77772ddf079b83271f0dcd9421a41a87196b19a1))

## [0.18.0](https://github.com/ispx-limited/cpe-labs/compare/v0.17.1...v0.18.0) (2026-12-13)


### Added

* **harness:** put an emulated gateway's WAN on a real segment, behind a BNG ([#112](https://github.com/ispx-limited/cpe-labs/issues/112)) ([02421a7](https://github.com/ispx-limited/cpe-labs/commit/02421a7852fe3fad7095f1fc22d8944b65353881))

## [0.17.1](https://github.com/ispx-limited/cpe-labs/compare/v0.17.0...v0.17.1) (2026-12-12)


### Fixed

* **prplos:** an empty HOME_VENDOR_CLASS sends no vendor class ([#109](https://github.com/ispx-limited/cpe-labs/issues/109)) ([4ca36ef](https://github.com/ispx-limited/cpe-labs/commit/4ca36ef2635a1c6a3360177f61d68f37be2b77d5))

## [0.17.0](https://github.com/ispx-limited/cpe-labs/compare/v0.16.1...v0.17.0) (2026-12-12)


### Added

* **harness:** a device in the home on the prplOS gateway's LAN, to test what apps do to it ([#106](https://github.com/ispx-limited/cpe-labs/issues/106)) ([68cdfaf](https://github.com/ispx-limited/cpe-labs/commit/68cdfaf2adee7324940e77881fdd6372efc57266))

## [0.16.1](https://github.com/ispx-limited/cpe-labs/compare/v0.16.0...v0.16.1) (2026-12-11)


### Fixed

* **harness:** an OpenWrt app gets the settings its install passed ([#103](https://github.com/ispx-limited/cpe-labs/issues/103)) ([775db64](https://github.com/ispx-limited/cpe-labs/commit/775db6440d085931d49358df4c49bc8d1052225c))

## [0.16.0](https://github.com/ispx-limited/cpe-labs/compare/v0.15.0...v0.16.0) (2026-12-10)


### Added

* **harness:** an RDK-B gateway for the TR-069 and TR-369 control plane, with app installs ([#99](https://github.com/ispx-limited/cpe-labs/issues/99)) ([c2c04c5](https://github.com/ispx-limited/cpe-labs/commit/c2c04c559f61dc7e9ebe1f2d230a0e14078de13e))


### Fixed

* **harness:** OpenWrt apps can be uninstalled and get the gateway's DHCP and DNS ([#100](https://github.com/ispx-limited/cpe-labs/issues/100)) ([a6fd0a2](https://github.com/ispx-limited/cpe-labs/commit/a6fd0a2328a566d311078f576195aadc49991386))

## [0.15.0](https://github.com/ispx-limited/cpe-labs/compare/v0.14.0...v0.15.0) (2026-12-08)


### Added

* **harness:** an OpenWrt gateway with the iopsys TR-069 and TR-369 stack, built in Docker, that installs and runs USP Service apps ([#95](https://github.com/ispx-limited/cpe-labs/issues/95)) ([059cbe4](https://github.com/ispx-limited/cpe-labs/commit/059cbe4cd5271f0e28db50a7d350ca6ad3f3d8f5))

## [0.14.0](https://github.com/ispx-limited/cpe-labs/compare/v0.13.0...v0.14.0) (2026-12-07)


### Added

* **usp:** an app manifest runs as a TR-369 USP Service that registers its data model with a gateway's USP Broker ([#92](https://github.com/ispx-limited/cpe-labs/issues/92)) ([65061cd](https://github.com/ispx-limited/cpe-labs/commit/65061cd2ecb0556a95621558f13d86d203bd34cf))


### Fixed

* **harness:** the prplOS harness runs long console commands and onboards reliably ([#90](https://github.com/ispx-limited/cpe-labs/issues/90)) ([0c59f86](https://github.com/ispx-limited/cpe-labs/commit/0c59f86e0215b25a712ea1ae7cf6d5b06c538455))
* **usp:** GetSupportedDM reports the data model's schema, a table once as {i}, rather than each instance ([#91](https://github.com/ispx-limited/cpe-labs/issues/91)) ([8ec7434](https://github.com/ispx-limited/cpe-labs/commit/8ec7434bf9cf35e3f2a28c45d8b33acbab2c024b))

## [0.13.0](https://github.com/ispx-limited/cpe-labs/compare/v0.12.1...v0.13.0) (2026-12-07)


### Added

* **harness:** an emulated prplOS gateway, real firmware under QEMU, for testing app installs end to end ([#86](https://github.com/ispx-limited/cpe-labs/issues/86)) ([4333b5f](https://github.com/ispx-limited/cpe-labs/commit/4333b5f3145eb9fc0f6f19cc8a9823b5f83f3d75))


### Fixed

* **cwmp:** ChangeDUState reads each operation from a typed Operations element, as cwmp-1-2.xsd and real CPEs do ([#87](https://github.com/ispx-limited/cpe-labs/issues/87)) ([b22a73b](https://github.com/ispx-limited/cpe-labs/commit/b22a73bf67443bc3d86cdd1d3622fb982834e17c))

## [0.12.1](https://github.com/ispx-limited/cpe-labs/compare/v0.12.0...v0.12.1) (2026-11-05)


### Fixed

* **usp:** a reboot or factory reset over USP brings a dual-stack CPE back on both protocols ([#84](https://github.com/ispx-limited/cpe-labs/issues/84)) ([241010e](https://github.com/ispx-limited/cpe-labs/commit/241010e23fcbf416c2b637b73e01a666a0fb950d))

## [0.12.0](https://github.com/ispx-limited/cpe-labs/compare/v0.11.0...v0.12.0) (2026-11-05)


### Added

* **profiles:** a Zyxel WX3100-T0 mesh extender, paired with the EX3301-T0 gateway profile ([#81](https://github.com/ispx-limited/cpe-labs/issues/81)) ([c3a547d](https://github.com/ispx-limited/cpe-labs/commit/c3a547d6793d8ea62fb32d1664b37fdc8b0a7ea5))
* **profiles:** the EX3301-T0 declares its two firmware banks, so a USP controller can upgrade it ([#82](https://github.com/ispx-limited/cpe-labs/issues/82)) ([ee695eb](https://github.com/ispx-limited/cpe-labs/commit/ee695eb016159778ea5b9a5db2779160c4120600))

## [0.11.0](https://github.com/ispx-limited/cpe-labs/compare/v0.10.1...v0.11.0) (2026-11-05)


### Added

* **profiles:** a Zyxel EX3301-T0 gateway with two WX3100-T0 mesh extenders, dual-stack ([#78](https://github.com/ispx-limited/cpe-labs/issues/78)) ([a855b2c](https://github.com/ispx-limited/cpe-labs/commit/a855b2c452703c1e95fb736b202a472489010ac4))

## [0.10.1](https://github.com/ispx-limited/cpe-labs/compare/v0.10.0...v0.10.1) (2026-10-09)


### Fixed

* **harness:** the NAT container's UDP conntrack timeout is set the way Docker honours ([#73](https://github.com/ispx-limited/cpe-labs/issues/73)) ([46af458](https://github.com/ispx-limited/cpe-labs/commit/46af458c6ec7dcb072c49f779fdf6720f046a422))

## [0.10.0](https://github.com/ispx-limited/cpe-labs/compare/v0.9.1...v0.10.0) (2026-10-09)


### Added

* **cwmp:** a STUN client keeps a NAT binding open and answers UDP connection requests (TR-069 Annex G) ([#71](https://github.com/ispx-limited/cpe-labs/issues/71)) ([5db1761](https://github.com/ispx-limited/cpe-labs/commit/5db17619e6944a6a08e78f93dc0bc15ad33d2fdb))

## [0.9.1](https://github.com/ispx-limited/cpe-labs/compare/v0.9.0...v0.9.1) (2026-09-26)


### Fixed

* **cwmp:** the periodic timer is re-armed after every tick and says so ([#68](https://github.com/ispx-limited/cpe-labs/issues/68)) ([d9e4f10](https://github.com/ispx-limited/cpe-labs/commit/d9e4f104c29d597ff61ca3de3463d347247e8d65))

## [0.9.0](https://github.com/ispx-limited/cpe-labs/compare/v0.8.0...v0.9.0) (2026-09-15)


### ⚠ BREAKING CHANGES

* **usp:** every simulated USP agent now presents a different endpoint ID, for example os::0000C5-TEST0001 where it was os::0000C5TEST0001. A controller that already knows the agents sees them under new identities, and broker ACLs or credentials keyed on the old ID, or on a password derived from it, need updating.

### Fixed

* **cwmp:** a connection request session carries only its own event ([#67](https://github.com/ispx-limited/cpe-labs/issues/67)) ([8593368](https://github.com/ispx-limited/cpe-labs/commit/85933683d2756ceb2ea742c86b20a40b83ed4da7))
* **usp:** endpoint IDs use the TR-369 os form, &lt;OUI&gt;-&lt;SerialNumber&gt; ([#62](https://github.com/ispx-limited/cpe-labs/issues/62)) ([524431f](https://github.com/ispx-limited/cpe-labs/commit/524431f5d14b024e80daeda190821c1aed3219c3))
* **usp:** the MQTT reply-to escapes only slashes, as R-MQTT.24 requires ([#65](https://github.com/ispx-limited/cpe-labs/issues/65)) ([fa54080](https://github.com/ispx-limited/cpe-labs/commit/fa540803fda9b1242c53d48fba1ce9e5a1e33177))

## [0.8.0](https://github.com/ispx-limited/cpe-labs/compare/v0.7.0...v0.8.0) (2026-09-13)


### Added

* **cwmp:** a profile can defer parameters so SetParameterValues answers Status 1 ([#61](https://github.com/ispx-limited/cpe-labs/issues/61)) ([e406ccb](https://github.com/ispx-limited/cpe-labs/commit/e406ccb043fd28de887c29db62b7c2caa8698283))
* **profiles:** a Sagemcom FAST5599 whose uplink is the last port and whose accounts are not Device.Users ([#57](https://github.com/ispx-limited/cpe-labs/issues/57)) ([4bc650a](https://github.com/ispx-limited/cpe-labs/commit/4bc650a70495dacf36ad78ac23ebddda23425c0d))
* **profiles:** a TR-098 gateway that supports bulk data collection ([#58](https://github.com/ispx-limited/cpe-labs/issues/58)) ([43f8716](https://github.com/ispx-limited/cpe-labs/commit/43f871649230d5456d4d7250c121a9dd151b7da7))
* **profiles:** an ASUS RT-AX88U that keeps its mesh, site survey and remote access under vendor trees ([#56](https://github.com/ispx-limited/cpe-labs/issues/56)) ([8a04ff3](https://github.com/ispx-limited/cpe-labs/commit/8a04ff374813bcf607ebaf56bb1bd772edd231e1))


### Fixed

* **profiles:** every example declares where its ACS credentials live ([#60](https://github.com/ispx-limited/cpe-labs/issues/60)) ([d35d347](https://github.com/ispx-limited/cpe-labs/commit/d35d347c9ba36c8cc09623d8ffcdc39609ba393f))

## [0.7.0](https://github.com/ispx-limited/cpe-labs/compare/v0.6.0...v0.7.0) (2026-08-24)


### Added

* **profiles:** the NVG and FAST5598 expose their local account tables ([#54](https://github.com/ispx-limited/cpe-labs/issues/54)) ([fdd827d](https://github.com/ispx-limited/cpe-labs/commit/fdd827dc7e947602f724234689a07adf87f354f4))
* **release:** the changelog is generated and published on the docs site ([#37](https://github.com/ispx-limited/cpe-labs/issues/37)) ([d4f110d](https://github.com/ispx-limited/cpe-labs/commit/d4f110dd23126d72cab1d0c6e20cb2149553775e))
* **softwaremodules:** TR-157 software modules with an app that extends the data model ([#49](https://github.com/ispx-limited/cpe-labs/issues/49)) ([70c9cbd](https://github.com/ispx-limited/cpe-labs/commit/70c9cbdfa972e6fd2f16275cff660f37611ff3b6))
* **usp:** an agent can lose its uplink without telling the broker ([#51](https://github.com/ispx-limited/cpe-labs/issues/51)) ([ca3913d](https://github.com/ispx-limited/cpe-labs/commit/ca3913d350df428610e9ae9b0cf061803062a50e))
* **usp:** bulk data profiles push reports as the Push! event ([#50](https://github.com/ispx-limited/cpe-labs/issues/50)) ([ec36670](https://github.com/ispx-limited/cpe-labs/commit/ec366709dbf29da51ff5d5a12afa4eb4b032d6a4))


### Fixed

* **profiles:** the boot Inform after a firmware Download carries the new version ([#48](https://github.com/ispx-limited/cpe-labs/issues/48)) ([0e22d5f](https://github.com/ispx-limited/cpe-labs/commit/0e22d5f37329940650079ccc7ed8d748d555f816))
* **profiles:** the Calix link fault lasts long enough to be seen ([#52](https://github.com/ispx-limited/cpe-labs/issues/52)) ([0cd9252](https://github.com/ispx-limited/cpe-labs/commit/0cd92527547dff76ae54f95808bb8ed27e9bfcba))
* **profiles:** the Calix link fault takes fifty agents dark, not the process ([#53](https://github.com/ispx-limited/cpe-labs/issues/53)) ([bb8acea](https://github.com/ispx-limited/cpe-labs/commit/bb8aceaf7bf4d10f1663f298b262049c29193fa1))

## 0.6.0 (2026-08-20)

### Added

* Triggered diagnostics on the simulated CPEs, including a neighbour scan, on
  both data model families.
* NAT port-mapping tables that start empty and count what the ACS adds.
* TR-104 voice on the ARRIS profile, with scripted call activity.
* Device-internal writes honor the notification attributes set by the ACS.
* icwmp, a real TR-069 client, runs in a container alongside the simulators.
* Sagemcom F@ST 5280 and ARRIS NVG599 reference gateway profiles.

### Fixed

* The ARRIS voice pool is sized for the whole fleet.
* Echo timestamps expand as the profile declares.
