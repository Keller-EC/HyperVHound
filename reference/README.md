# Nodes and relationships

| Node | Meaning |
|---|---|
| [HyperV_Host](HyperV_Host.md) | The Hyper-V service of one server |
| [HyperV_VM](HyperV_VM.md) | A virtual machine |

| Relationship | From | To | Used in pathfinding |
|---|---|---|---|
| [HyperV_AdminOf](HyperV_AdminOf.md) | User, group or computer | HyperV_Host | yes |
| [HyperV_Runs](HyperV_Runs.md) | Computer | HyperV_Host | yes |
| [HyperV_ControlsVM](HyperV_ControlsVM.md) | HyperV_Host | HyperV_VM | yes |
| [HyperV_HostsVM](HyperV_HostsVM.md) | HyperV_Host | HyperV_VM | no |
| [HyperV_GuestIs](HyperV_GuestIs.md) | HyperV_VM | Computer | yes |
| [HyperV_PossibleGuest](HyperV_PossibleGuest.md) | HyperV_VM | Computer | no |

BloodHound decides for a whole kind of relationship whether pathfinding uses it. That is why uncertain or protected cases have their own kinds.

A property that is absent could not be read. It never means "no".
