# HyperV_Host

The Hyper-V service of one server. It is separate from the `Computer` node, because a Hyper-V administrator is not always an administrator of the server.

The ID is `<SID of the computer>-HYPERV`. With `--no-ldap` it is built from the host name, for example `HV01-HYPERV`, and the node is not linked to Active Directory.

| Property | Type | Meaning |
|---|---|---|
| `name` | string | `HYPER-V@` and the DNS name of the server |
| `hostname` | string | Computer name |
| `computersid` | string | SID of the computer in Active Directory |
| `collected` | boolean | Whether the list of machines was read |
| `collectionstatus` | string | Status of the host, see the [README](../README.md#host-statuses-and-exit-codes) |
| `vmcount` | number | Number of virtual machines |
| `localadmincount` | number | Local accounts in Hyper-V Administrators. They do not exist in Active Directory and have no relationship |
| `environmentid` | string | Same as the ID |

A host that was found in Active Directory but could not be read stays in the graph with its status. The saved query "Hyper-V: hosts with missing data" lists such hosts.
