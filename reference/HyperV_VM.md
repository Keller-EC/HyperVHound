# HyperV_VM

A virtual machine as its host describes it.

The ID is `<SID of the host computer>-<GUID of the machine>`. The GUID alone is not unique: an imported copy can keep it. The query "Hyper-V: machines with the same GUID on several hosts" finds such copies.

| Property | Type | Meaning |
|---|---|---|
| `name` | string | Label of the machine and its host |
| `vmname` | string | Label of the machine |
| `vmid` | string | GUID of the machine |
| `state` | string | `running`, `off`, `saved`, `paused` and others |
| `generation` | number | 1 or 2 |
| `configversion` | string | Version of the machine configuration |
| `replicationmode` | string | `none`, `primary`, `replica`, `test_replica` or `extended_replica` |
| `securebootenabled` | boolean | Secure Boot |
| `vtpmenabled` | boolean | Virtual TPM. It does not protect the machine from its host |
| `shielded` | boolean | Whether the machine is shielded now. Hyper-V reports it only for running machines |
| `shieldingrequested` | boolean | Whether shielding is configured |
| `guestfqdn` | string | DNS name reported by the guest |
| `guestos`, `guestosversion` | string | Operating system reported by the guest |
| `notes` | string | Notes of the machine, only with `collect --notes`. May contain passwords |
| `environmentid` | string | ID of the host |

The guest itself reports the `guest*` properties, so an administrator of the guest can fake them.

If `notes` is missing, either the machine has no notes or they were not collected.
