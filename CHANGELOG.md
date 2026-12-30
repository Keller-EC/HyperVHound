# Changelog

Versions follow [Semantic Versioning](https://semver.org).

## v0.2.0

- `collect --notes` reads the notes of virtual machines and adds them to the graph. It is off by default, because administrators sometimes keep passwords there.

The BloodHound extension has not changed, v0.3.1 does not have to be installed again.

## v0.1.0

First release.

- Collects virtual machines, their shielding, guest names and the members of Hyper-V Administrators over WMI and SAMR.
- Finds Hyper-V hosts in Active Directory and links machines, hosts and administrators to it.
- Collects several hosts at the same time, checks the password once and writes a report.
- Contains a BloodHound extension with six relationships, saved queries and Tier Zero rules.
