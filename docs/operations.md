# Operations

## Metrics (`:9090/metrics`)

| Metric | Meaning |
|---|---|
| `scseries_csp_requests_total{route,method,code}`, `scseries_csp_request_duration_seconds` | CSP API traffic from the HPE driver |
| `scseries_csp_array_requests_total{method,object,code}`, `..._duration_seconds` | Storage Center REST calls (`code="0"` = transport error) |
| `scseries_csp_leader` | 1 on the leader |
| `scseries_array_up`, `scseries_array_status{status}` | REST reachability, array status (Up / Degraded / Down) |
| `scseries_array_disks{class,state}` | Disks per class: healthy, unhealthy, spare |
| `scseries_array_active_alerts{severity}` | Active, unacknowledged array alerts |
| `scseries_array_capacity_bytes{kind}` | available, free, used, allocated, configured |
| `scseries_array_shared_luns`, `scseries_server_shared_luns{server}` | LUN numbers a server sees for more than one volume (see below) |

Array health is polled by the leader (`monitor.interval`, default 60 s) with the backend credentials.

## Alerts (`prometheusRule.enabled`)

| Alert | Triggers when |
|---|---|
| `ScseriesCSPNoLeader` | no replica is leader for 2 min (provisioning and attach fail) |
| `ScseriesCSPLeaderFlapping` | more than 6 leadership changes in 30 min |
| `ScseriesCSPRequestErrors`, `ScseriesArrayCallErrors` | sustained 5xx answers from the CSP, or failing array calls |
| `ScseriesArrayUnreachable`, `ScseriesArrayPollStale` | the array REST API is down, or no successful health poll for 10 min |
| `ScseriesArrayDegraded` | array status is not Up for 10 min |
| `ScseriesArrayUnhealthyDisks`, `ScseriesArrayNoSpares` | failed disks, or a disk class without spares |
| `ScseriesArrayCriticalAlerts` | unacknowledged Critical, Emergency or Down alerts on the array |
| `ScseriesArrayFreeSpaceLow` | free space below `freeSpaceWarningRatio` (thin volumes only consume space as written) |

## Audit

`scseries-csp audit` compares the CSP folders with the cluster and exits 2 on findings. `audit.enabled` runs it as a CronJob; a failed Job is the signal.

| Finding | Meaning | `--fix` |
|---|---|---|
| `orphan-volume` | volume without a PV (e.g. a PV deleted with `Retain`) | report only |
| `missing-volume` | PV whose volume is gone | report only |
| `stale-mapping` | mapping without a VolumeAttachment | `stale-mapping`: unmaps |
| `stale-server` | server object without a cluster node | `stale-server`: deletes it if nothing is mapped |

Limit repairs with `--fix-match <regex>` on the volume or server name.

## Upgrades

- The CSP is stateless; a rolling update keeps one replica serving (the standby forwards).
- The HPE CSI Driver dependency is pinned. Test new driver releases with `hack/csi-e2e.sh` before raising the pin.
- Server objects written by older releases (`kube-dc-node-uuid=` tags) are still recognised.

## Credentials

- **Backend Secret** (`array.credentials.existingSecret`): keys `serviceName`, `servicePort`, `backend`, `username`, `password`.
  To rotate the password:
  1. `hack/sc-maint.py csp-user --reset-password`.
  2. Update the Secret.
  3. Restart the CSP pods.

  Existing tokens are rejected at the next array login, and the driver logs in again.
- **Token key** (`csp.tokenKey.existingSecret`, key `token-key` = base64 of 32 bytes): generated once by the chart and kept across upgrades. Rotating it invalidates all tokens; the driver logs in again automatically.

## Shared LUN numbers

The array numbers LUNs per front-end port pair, not per server, and keeps each
volume on one pair. `MapToServer` takes no LUN request (tested on SCOS 7.2,
REST API 3.0 and 3.4: other fields are ignored, mapping profiles cannot be
created or changed). Two volumes on one server can therefore both be LUN 1, one
on each pair. That is valid SCSI, and the CSP cannot prevent it.

HPE CSI Driver 3.3.0 rescans `- - <lun>` on every HBA connected to the volume's
targets, which on these hosts is every HBA: it reaches the other volume with the
same number too. A volume the node had just unstaged, but that was not unmapped
yet, comes back, multipathd builds a map for it, and the map goes stale once the
volume is unmapped. When the array later gives that LUN number to a new volume
on the same pair, staging fails with "device not found with serial …".
HPE also reads the unit serial (VPD page 0x80) of Compellent paths, which it
cannot parse, so its own stale-path cleanup never runs for this array.

The chart therefore installs a patched node plugin (`hpe-node/`): rescans and
remap checks go to the volume's own SCSI targets (`<channel> <target> <lun>`),
and Compellent paths are identified by their NAA serial. Shared LUN numbers are
harmless with it. The CSP logs a warning when a publish lands on a shared LUN,
and the monitor exports the count; `hack/sc-probe.py luns` lists them.

A map left behind by the unpatched plugin stays until it is flushed on the node
(`multipath -ll` shows it with failed paths and no holder):
`multipath -f <map> && multipath`.

## Troubleshooting

| Symptom | Cause |
|---|---|
| PVC Pending, controller log: `Post "http://<csp>:8080/containers/v1/tokens": ... i/o timeout` | the CNI applies the CSP's NetworkPolicy to the host-network HPE controller; set `networkPolicy.hostNetworkCIDRs` |
| PVC Pending: "no topology key found for node" | node lacks the `csi.hpe.com/zone` label, or the node plugin has not restarted since it was added |
| Pod: "device not found with serial …" | the node's multipath configuration does not claim the volume (WWID exception, `find_multipaths`), or no FC path to the array, or a stale map from an unpatched node plugin holds the paths (see "Shared LUN numbers") |
| Importer or VM pod: "Permission denied" on `/dev/...` | containerd `device_ownership_from_security_context` is off |
| PV stays Released, or the volume cannot attach to another node (Multi-Attach); node plugin: "Error deleting device dm-N: dm-N is used either by LVM or other dm Device" | the host activated LVM inside the volume (a tenant volume group); deactivate it and install the host LVM filter (node requirements, "Host LVM") |
| Node `kubevirt.io/schedulable=false`, virt-handler "too many open files" | `fs.inotify.max_user_instances` too low |
| CSP log: "WWPNs … belong to SC servers outside folder" | ports pinned in a legacy server object, see [array setup](array-setup.md) |
| CSP log: "storage center certificate fingerprint … is not pinned" | certificate changed, or a controller with its own certificate; add its fingerprint |
| Snapshot fails: "never been written" | Storage Center cannot snapshot a volume without data |
| Live migration never schedules | VMs on `host-model` across CPU generations; set a common CPU model |
