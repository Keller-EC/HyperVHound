# HyperV_GuestIs

From [HyperV_VM](HyperV_VM.md) to `Computer`. Used in pathfinding.

## Meaning

The guest reported a DNS name, and exactly one computer in Active Directory has it.

| Property | Meaning |
|---|---|
| `scpconfirmed` | The computer registered itself in Active Directory as a Hyper-V guest. This does not prove that it runs on this host |
| `ambiguous` | Several machines report the same computer, check which one is real |

## Abuse

Whoever controls the machine from outside controls this computer, including its account in the domain.

## Remediation

Break the path before this point: see [HyperV_AdminOf](HyperV_AdminOf.md) and [HyperV_ControlsVM](HyperV_ControlsVM.md).

## Limitations

An administrator of the guest can fake the name. Such a machine adds a false path, but it cannot hide the real one: with `ambiguous` both stay in the graph.
