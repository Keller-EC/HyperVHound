# HyperVHound

[![CI](https://github.com/Keller-EC/HyperVHound/actions/workflows/ci.yml/badge.svg)](https://github.com/Keller-EC/HyperVHound/actions/workflows/ci.yml)

HyperVHound collects data from Hyper-V hosts for [BloodHound](https://bloodhound.specterops.io/). It shows who manages a host, which virtual machines run there and which domain computers they are.

A regular Active Directory collection does not show that a domain controller is a virtual machine on an ordinary server. Whoever manages that server can read the disk of the domain controller, and often these are more people than the domain has administrators.

```mermaid
graph LR
    alice([ALICE]) -->|MemberOf| ops([HYPERV-OPERATORS])
    ops -->|HyperV_AdminOf| host[Hyper-V on HV01]
    hv01[HV01] -->|HyperV_Runs| host
    host -->|HyperV_ControlsVM| vm[Virtual machine DC01]
    vm -->|HyperV_GuestIs| dc[DC01]
    dc -->|DCFor| domain{{CONTOSO.LOCAL}}
```

The tool only reads. It changes nothing on hosts, in virtual machines or in Active Directory.

Use it only on systems that you own or have written permission to test.

## Requirements

| What | Version |
|---|---|
| Computer that runs the tool | Windows or Linux, amd64 or arm64 |
| Memory and disk | 300 MB of memory and 50 MB of disk space for 500 hosts with 50 machines each, measured with generated data. Small networks need much less |
| Hyper-V host | Tested on Windows Server 2022. Others: see [limitations](#limitations) |
| BloodHound | 9.9.0 or newer with the graph in PostgreSQL. Tested on Community Edition 9.11.2 |

Network access from the computer that runs the tool:

| To | TCP port | Why |
|---|---|---|
| Hyper-V host | 135 and the dynamic RPC ports, 49152-65535 by default | WMI, required |
| Hyper-V host | 445 | Members of Hyper-V Administrators over SAMR. Without it they are read over WMI, which takes about 5 seconds longer |
| Domain controller | 636 or 389 | LDAP, not needed with `--no-ldap` |

## Installation

Download the archive for your system from [Releases](https://github.com/Keller-EC/HyperVHound/releases). It contains one executable file, nothing has to be installed.

Check the download before you run it. `checksums.txt` has the SHA-256 of every file:

```sh
sha256sum --ignore-missing -c checksums.txt
```

```powershell
Get-FileHash .\hypervhound_v0.1.0_windows_amd64.zip
```

The attestation proves that the file was built from this repository by its release workflow:

```sh
gh attestation verify hypervhound_v0.1.0_windows_amd64.zip --repo Keller-EC/HyperVHound
```

Or build it yourself with Go 1.26 or newer:

```sh
go install github.com/Keller-EC/HyperVHound/cmd/hypervhound@latest
```

## Try it without a lab

`examples/contoso` holds invented data: a small domain in the SharpHound format and snapshots of two Hyper-V hosts.

1. Write the BloodHound extension and build the graph:

   ```sh
   hypervhound schema -o out
   hypervhound build --from-raw examples/contoso/raw -o out
   ```

2. In BloodHound open **Administration** > **OpenGraph Management**, click **Upload File** and choose `hypervhound-schema-v0.3.1.zip`.
3. Click **Quick Upload** and choose the four files from `examples/contoso/ad` and both JSON files from `out`.
4. When the upload is complete, open **Explore** > **Pathfinding** and search from `ALICE@CONTOSO.LOCAL` to `CONTOSO.LOCAL`.

There is no path from `BOB@CONTOSO.LOCAL`.

## Usage

Install the extension in BloodHound once, as in steps 1 and 2 above. Collect Active Directory with SharpHound as usual, HyperVHound does not replace it. Then collect the hosts:

```sh
# find the Hyper-V hosts in Active Directory
hypervhound collect --discover -d contoso.local -u collector

# selected hosts
hypervhound collect -t HV01,HV02 -d contoso.local -u collector

# a file with one host per line
hypervhound collect --target-file hosts.txt -d contoso.local -u collector

# one host outside a domain, with a local account
hypervhound collect -t 192.0.2.10 -d HV01 -u Administrator --no-ldap
```

The tool asks for the password. It can also be piped to the standard input. `-p` works too, but then the password is visible in the process list.

The output directory receives:

| File | Content |
|---|---|
| `*_hyperv.json` | Hosts and virtual machines |
| `*_ad_links.json` | Relationships with Active Directory |
| `*_report.txt` | What was collected, what is missing and why |

Upload both JSON files. **Do not put them into one ZIP:** BloodHound 9.11.2 then drops all relationships and still reports success.

### Options of `collect`

| Option | Default | Meaning |
|---|---|---|
| `-t`, `--target` | | Hosts, separated by commas |
| `--target-file` | | File with one host per line, `#` starts a comment |
| `--discover` | | Find the hosts in Active Directory |
| `-u`, `--username` | | `USER` with `-d`, `DOMAIN\USER` or `USER@DOMAIN` |
| `-d`, `--domain` | | Domain of the account, or the host name for a local one |
| `-p`, `--password` | asked for | Password |
| `--dc` | from DNS | Domain controller |
| `--ldap-scheme` | `auto` | `auto`, `ldaps`, `starttls` or `ldap` |
| `--no-ldap` | | Do not use Active Directory. The graph is then not linked to it |
| `-o`, `--output` | `out` | Output directory |
| `--save-raw` | | Also save the collected data for the `build` command |
| `--notes` | off | Also read the [notes of the machines](#notes-of-virtual-machines), which may contain passwords |
| `--workers` | `10` | Hosts collected at the same time |
| `--connect-timeout` | `5s` | Time to wait for a host to answer |
| `--host-timeout` | `2m` | Time limit for one host |

`hypervhound build --from-raw DIR` builds the graph again from data saved with `--save-raw`, without network access.

### Host statuses and exit codes

| Status | Meaning |
|---|---|
| `ok` | Everything was read |
| `partial` | The machines were read, something else was not |
| `no_rights` | The account may not read Hyper-V |
| `auth_failed` | The host did not accept the login |
| `not_hyperv` | The Hyper-V role is not installed |
| `unreachable` | No connection |
| `timeout` | No answer in time |
| `error` | Another problem, see the report |
| `canceled` | Stopped with Ctrl+C before the host was finished |

| Exit code | Meaning |
|---|---|
| 0 | All hosts have the status `ok` |
| 1 | Nothing was collected, or the program could not start |
| 2 | A part was collected |

## Required rights

Tested on Windows Server 2022:

| Account | Virtual machines | Members of Hyper-V Administrators |
|---|---|---|
| Domain user | no | no |
| Domain user in Distributed COM Users and Remote Management Users | no | no |
| **Domain user in Hyper-V Administrators** | yes | yes |
| Local administrator of the host | yes | yes |
| Local account with `--no-ldap` | yes | Domain members have no SID and are left out if port 445 is closed |

Hyper-V Administrators is enough, but it is not a read-only right: its members control every machine on the host. No weaker right that works was found. Protect the account and remove it from the group after the collection.

## Account lockout

The password is checked once before hosts are collected in parallel. With LDAP the domain controller checks it. With `--no-ldap` the hosts are tried one by one until the first accepts the password, and a rejected password stops the run.

With `--no-ldap` all hosts are expected to accept the same password. Collect hosts with different local passwords in separate runs.

## Traces

The tool does not hide. With the default audit policy of Windows Server 2022 one run leaves these events in the Security log:

| Where | Event | Content |
|---|---|---|
| Host | 4624, 4634 | Network logon over NTLM, with the address of the collecting computer |
| Host | 4799 | The members of Hyper-V Administrators were read, with the account name |
| Domain controller | 4776 | NTLM validation of the account |
| Domain controller | 4624, 4634 | LDAP logon |
| Both | 4625 | Only if the login fails |

For detection, 4799 for the SID `S-1-5-32-578` from a network logon is the most specific sign.

## Notes of virtual machines

Administrators can write free text into the notes of a machine, and sometimes they keep passwords there. By default the tool does not read the notes. With `--notes` it adds them to the graph as the property `notes`:

```sh
hypervhound collect --discover -d contoso.local -u collector --notes
```

Find the machines with notes on the **Cypher** tab in BloodHound:

```cypher
MATCH (vm:HyperV_VM) WHERE vm.notes IS NOT NULL RETURN vm
```

The notes are stored as plain text in the JSON files and in BloodHound, where everybody with access can read them. The program prints a warning when the files contain notes. A note longer than 4096 characters is cut.

## What is not collected

The custom key-value data that guests exchange with the host is never read. It is not needed for the graph, and scripts sometimes leave passwords there.

The output describes your infrastructure. Treat it as confidential, even without notes.

## Limitations

- Windows Server 2016, 2019 and 2025 and hosts in other languages were not tested. On Windows 11 only the WMI queries were tested.
- For `--notes` the query was tested on a Windows 11 Hyper-V host, a complete run over the network was not.
- Domain controllers that require LDAP channel binding are not supported. Required LDAP signing works if the domain controller offers LDAPS or StartTLS.
- The certificate of the domain controller is not verified. The login is always NTLM, so members of Protected Users cannot be used.
- Accounts and computers are looked up in one domain only.
- A machine is linked to its computer by the name that the guest reports. An administrator of the guest can fake it.
- A machine that is off reports no name. If its label matches a computer, the graph shows `HyperV_PossibleGuest`, which is not used in pathfinding.
- Shielding with keys on the host itself protects less than Host Guardian Service, and the tool cannot tell them apart.
- Failover clusters, replicas and SCVMM get no special treatment. Every node of a cluster is collected as a separate host.

## Graph

All nodes and relationships are described in [reference](reference/README.md). The extension also contains saved queries and rules that put the hosts of domain controllers into Tier Zero.

## Contributing

Bug reports and test results from other Windows versions are welcome, see [CONTRIBUTING](CONTRIBUTING.md). Report vulnerabilities as described in [SECURITY](SECURITY.md).

## License

Copyright 2026 Keller-EC. Licensed under the [Apache License 2.0](LICENSE).

HyperVHound is not affiliated with SpecterOps or Microsoft.
