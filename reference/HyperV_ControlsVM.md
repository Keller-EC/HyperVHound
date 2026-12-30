# HyperV_ControlsVM

From [HyperV_Host](HyperV_Host.md) to [HyperV_VM](HyperV_VM.md). Used in pathfinding.

## Meaning

The machine is not shielded, so whoever manages the host controls it.

## Abuse

The disk of the machine can be read and changed from outside, without an account in the guest. For a domain controller this includes `NTDS.dit` with the password hashes of the whole domain. An export or a checkpoint gives a copy of the disk while the machine keeps running.

## Traces

Look for exports, checkpoints and changed settings on the host in `Microsoft-Windows-Hyper-V-VMMS`. Reading a disk file leaves an event only if auditing is configured for it. The guest notices nothing.

## Remediation

- Protect the host at the same level as its most important machine. The host of a domain controller belongs to Tier Zero.
- Run domain controllers on separate hosts with their own administrators.
- Consider shielded machines with Host Guardian Service.

## Limitations

Disk encryption inside the guest makes this harder and is not visible from the host. If the shielding state could not be read, the machine counts as not shielded: a missed path is worse than an extra one.
