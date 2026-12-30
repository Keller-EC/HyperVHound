# HyperV_Runs

From `Computer` to [HyperV_Host](HyperV_Host.md). Used in pathfinding.

## Meaning

Hyper-V runs on this computer. An administrator of the computer controls its Hyper-V service.

If the host is a virtual machine itself, the path goes on through [HyperV_GuestIs](HyperV_GuestIs.md) to the host below it.

## Abuse

Local administrators have full access to Hyper-V. There is nothing more to do than to use its management tools or the disk files.

## Remediation

Limit who can administer the server, and keep other roles and services off Hyper-V hosts.
