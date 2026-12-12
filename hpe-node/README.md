# Patched HPE CSI node plugin

The chart's `hpeCsiDriver.images.csiNodeDriver` is HPE CSI Driver v3.3.0 with
the patch in `patches/` applied to its vendored
[common-host-libs](https://github.com/hpe-storage/common-host-libs). Only
`/bin/csi-driver` is rebuilt; the image is HPE's release image (pinned by
digest) with that one file replaced. The controller keeps HPE's image.

What the patch changes, and why (see docs/operations.md, "Shared LUN numbers"):

- FC rescans and the remap check use the volume's own SCSI targets
  (`/sys/class/fc_remote_ports/*/scsi_target_id`, scan string
  `<channel> <target> <lun>`). HPE 3.3.0 scopes them to the HBAs connected to the
  volume's target ports, which on an SC Series host are all HBAs, so a rescan
  for LUN 1 reached every volume numbered 1 on the other port pair.
- Compellent paths (vendor `COMPELNT`) are identified by their NAA designator,
  the volume serial: the sysfs WWID, and VPD page 0x83 for a fresh inquiry.
  HPE read VPD page 0x80 (`00055c84-000006db`), which it cannot split and which
  never equals the volume serial, so remap detection and stale path cleanup
  never ran for this array. A path still counts as remapped only when a fresh
  inquiry returns the new volume's serial.

## Build

```sh
hpe-node/build.sh v3.3.0-sc.1                 # local image docker.io/shalb/hpe-csi-driver:v3.3.0-sc.1
PUSH=1 hpe-node/build.sh v3.3.0-sc.1          # and push (podman reads ~/.docker/config.json)
```

Then pin the pushed digest in `charts/scseries-csp/values.yaml`.

## Test

The patch is a commit on common-host-libs `de6d01c` (the commit csi-driver
v3.3.0 vendors) and carries unit tests; run them there:

```sh
git clone https://github.com/hpe-storage/common-host-libs && cd common-host-libs
git checkout de6d01c32495 && git am ../scseries-csp/hpe-node/patches/*.patch
go test -vet=off -mod=vendor ./linux/ ./sgio/
```

(`-vet=off`: the unpatched tree already fails `go vet` on format strings.)

## Moving to a new HPE release

Re-apply the patch to the common-host-libs commit the new csi-driver vendors,
run its tests, update `CSI_DRIVER_REF`, `CSI_DRIVER_COMMIT` and `BASE` in the
Dockerfile, and build. Drop the patch once HPE ships equivalent changes.
