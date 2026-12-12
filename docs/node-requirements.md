# Node requirements

Every node that may attach SC volumes needs the following.

## Packages and HPE node plugin

- `multipath-tools` (multipathd running) and `sg3-utils`.
- The chart configures the HPE node plugin with `disableNodeConformance`, `disableNodeConfiguration` and `disableNodeMonitor`. It therefore installs no packages, does not rewrite `/etc/multipath.conf`, and never removes multipath devices it does not own. The settings below are the node's responsibility.

## Multipath

1. **Finite queueing and WWID exceptions.** The built-in `COMPELNT` entry queues I/O forever on total path loss, which hangs pods, VMs and CSI unstage. Generate a drop-in per array serial:
   ```bash
   hack/multipath-config.sh <ssn> [<ssn>...] | sudo tee /etc/multipath/conf.d/sc-series.conf
   sudo multipathd reconfigure
   ```
   - `no_path_retry 24`: about 2 minutes of queueing, then I/O errors.
   - A `blacklist_exceptions` WWID entry for the array's volumes (`^36000d31<serial hex>00`), which excludes vVol protocol endpoints.
2. **Images that claim nothing by default** (`find_multipaths "strict"` plus `blacklist { wwid ".*" }`, a safe choice when hosts see other arrays' LUNs) also need [deploy/node/multipath-fc-worker.conf](../deploy/node/multipath-fc-worker.conf) (`find_multipaths greedy`). Otherwise CSI-attached volumes never get a dm device. With `on` instead of `greedy`, a volume seen on a single path also gets none.
3. **Verify:**
   ```bash
   multipath -v3 -d 2>&1 | grep -E 'whitelisted|blacklisted'
   ```
   SC volume paths should be whitelisted, and everything else (other arrays, local disks) blacklisted.

## Container runtime (KubeVirt / CDI)

KubeVirt virt-launcher and the CDI importer run as non-root. For raw block PVCs, containerd must hand device ownership to the pod:

```toml
# containerd 2.x (RKE2: /var/lib/rancher/rke2/agent/etc/containerd/config-v3.toml.tmpl)
[plugins."io.containerd.cri.v1.runtime"]
  device_ownership_from_security_context = true
```

Without it, importer and VM pods fail with "Permission denied" on `/dev/...` (the CDI importer: `qemu-img: ... Could not open '/dev/cdi-block-volume': Permission denied`).

- The HPE node plugin publishes a raw block volume as its own device node, owned by `root:root` with mode `0640`. Adding the `disk` group to the pod (what some platforms do for Ceph RBD devices, which are `root:disk 0660`) therefore does not help; the runtime has to hand the device to the pod's user.
- RKE2 1.32 and later read drop-ins, so the template need not be copied:
  ```toml
  # /var/lib/rancher/rke2/agent/etc/containerd/config-v3.toml.d/10-device-ownership.toml
  [plugins."io.containerd.cri.v1.runtime"]
    device_ownership_from_security_context = true
  ```
  Restart `rke2-agent` (workers) or `rke2-server` (servers) one node at a time; running containers keep running. Verify with `containerd config dump | grep device_ownership`: the rendered `config.toml` itself still shows `false`, the drop-in overrides it.
- It applies to containers created after the restart, on every node a VM may run on or migrate to.

## Host LVM

Tenants often put LVM inside raw block volumes: VM disks, database volumes. A host with the default LVM configuration scans every block device, and udev auto-activates any volume group it finds. Its LVs then hold the volume's multipath device. When the volume is released, `NodeUnstageVolume` fails with `Error deleting device dm-N: dm-N is used either by LVM or other dm Device`, so the volume can neither detach nor be deleted. If the volume moves to another node (live migration, RWX), the same volume group can be active on two hosts.

The host must never scan or activate LVM inside volumes it attaches for pods. For a host that uses no LVM itself, install [deploy/node/lvmlocal.conf](../deploy/node/lvmlocal.conf) as `/etc/lvm/lvmlocal.conf`. It sets two things:

```
devices {
	global_filter = [ "r|.*|" ]
}
activation {
	auto_activation_volume_list = [ ]
}
```

- **A host with its own LVM** (root on LVM, local data) accepts its own disks by stable name before the reject rule, and lists its own volume groups for auto-activation. If root is on LVM, rebuild the initramfs afterwards (`update-initramfs -u` or `dracut -f`).
- **LVM devices file** (`use_devicesfile = 1`, the default on RHEL 9 and later): LVM then uses only the devices listed in `/etc/lvm/devices/system.devices`, which protects the host as well. But if that file does not exist, for example on a host installed without LVM, LVM falls back to scanning every device. The filter above works whether or not the devices file is in use.
- **No restart needed.** The change applies to the next LVM command and the next udev event. A tenant volume group that is already active on the host stays active until you deactivate it:
  1. Check that nothing on the host uses its LVs: `dmsetup info -c -o name,open` shows open count 0, and `/proc/mounts` lists none of them.
  2. Run `vgchange -an <vg>` **before** writing the filter. Once the filter is in place, LVM no longer sees the VG.
  3. Deactivating removes only the host's device-mapper tables. The pod or VM keeps using the volume underneath.
- **Verify:** `pvs` and `vgs` print nothing, and `dmsetup ls` lists no tenant LVs.

This is not specific to SC volumes: Ceph RBD and other CSI block volumes need the same.

## Kernel limits

```
fs.inotify.max_user_instances = 8192
```

At the default 128, KubeVirt's virt-handler device plugins fail ("too many open files") and the node is marked `kubevirt.io/schedulable=false`.

## Topology label

The HPE node plugin reports topology only from the label `csi.hpe.com/zone`. Without it, provisioning fails with "no topology key found for node".

```bash
kubectl label node <node> csi.hpe.com/zone=<value>
kubectl -n <ns> delete pod -l app=hpe-csi-node --field-selector spec.nodeName=<node>
```

Label only nodes with working FC access. Use the same value in the StorageClass `allowedTopologies`.

## KubeVirt live migration

- VMs with `host-model` CPUs cannot migrate between CPU generations. Set a common model, either in the KubeVirt CR (`spec.configuration.cpuModel`) or per VM (`spec.domain.cpu.model`). The node label `cpu-model.node.kubevirt.io/<model>` shows what each node offers.
- VM disks must be RWX raw block. The chart's CDI integration makes that the default for DataVolumes on its StorageClasses.
- Set `evictionStrategy: LiveMigrate` on VMs.
