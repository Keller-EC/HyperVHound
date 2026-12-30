# HyperV_AdminOf

From a user, group or computer to [HyperV_Host](HyperV_Host.md). Used in pathfinding.

## Meaning

The principal is a direct member of the local group Hyper-V Administrators (`S-1-5-32-578`) on the server. On a domain controller the relationship starts at the built-in group of the domain.

Members manage every virtual machine of the host without being administrators of the server. SharpHound collects this group too, but BloodHound does not use it in pathfinding.

## Abuse

A member can manage the machines of the host with the regular Hyper-V tools: change their settings, export them, and reach their disks and consoles. What this means for a machine is described in [HyperV_ControlsVM](HyperV_ControlsVM.md).

## Traces

Look for changes of machines on the host in `Microsoft-Windows-Hyper-V-VMMS`. The network logon of the account is event 4624.

## Remediation

Treat the group like the local Administrators group. Remove members that do not manage virtual machines, and do not use one group for hosts of different importance.

## Limitations

Local accounts are only counted. If the status of the host is not `ok`, members may be missing.
