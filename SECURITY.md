# Security policy

## Supported versions

Only the latest release gets fixes.

## Reporting a vulnerability

Do not open a public issue. Use [Report a vulnerability](https://github.com/Keller-EC/HyperVHound/security/advisories/new) on the **Security** tab, only the maintainer can read it.

Describe the version, the steps and the impact. Use invented data instead of names, SIDs and addresses of a real network.

Examples of what counts:

- the tool changes something on a host or in Active Directory
- the password that you give the tool gets into the output, a log or an error message
- notes of virtual machines are read without `--notes`
- a virtual machine or a host can run code on the computer that collects, or write files there
- the tool can lock accounts despite the password check

The [limitations](README.md#limitations) in the README are known, for example that the certificate of the domain controller is not verified.

The attack paths that the tool shows are properties of Hyper-V and of your configuration, not vulnerabilities of HyperVHound.
