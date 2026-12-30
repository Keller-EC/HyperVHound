# HyperV_PossibleGuest

From [HyperV_VM](HyperV_VM.md) to `Computer`. Not used in pathfinding.

## Meaning

The guest did not report its name, for example because the machine is off, has no integration services or is shielded. Only the label that an administrator gave to the machine matches a computer in Active Directory.

`scpconfirmed` has the same meaning as in [HyperV_GuestIs](HyperV_GuestIs.md).

## What to do

Look at the machine in Hyper-V Manager, or collect the host again while the machine runs. A label can be out of date or belong to a test copy. A copy of a domain controller is as sensitive as the original.
