# HyperV_HostsVM

From [HyperV_Host](HyperV_Host.md) to [HyperV_VM](HyperV_VM.md). Not used in pathfinding.

## Meaning

The machine is shielded: its disks are encrypted and administrators of the host have no access to its console.

Hyper-V reports the actual state only for running machines. For the others the configured state `shieldingrequested` decides.

## Limitations

If the keys are stored on the host itself and not in Host Guardian Service, an administrator of the server may be able to get them. The collector cannot tell these cases apart, so check how the hosts are set up.
