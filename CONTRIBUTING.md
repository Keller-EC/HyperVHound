# Contributing

Bug reports, fixes and test results are welcome. Results from Windows Server 2016, 2019 and 2025, from hosts in other languages and from failover clusters help most, because none of them has been tested yet.

For a larger change open an issue first. A new node, relationship or dependency is easier to discuss before the code exists.

## Never post real data

Issues and pull requests are public. Reports, snapshots and graph files describe somebody's infrastructure, so do not attach them. Before you paste output, replace names of domains, hosts and users, SIDs and IP addresses. Never post passwords or hashes.

Tests and examples use invented data only: the domain `contoso.local`, hosts like `HV01` and `DC01`, SIDs like `S-1-5-21-1111111111-2222222222-3333333333` and addresses from `192.0.2.0/24`.

Test only on systems that you own or have written permission to test.

## What will not be merged

- Code that changes something on a host, in a virtual machine or in Active Directory. The collector only reads, and the linter rejects the WMI methods that can write.
- Reading `GuestExchangeItems`, or reading `Notes` without the option `--notes`. Both sometimes contain passwords, so nobody should collect them by accident.
- Features that hide the tool from detection.
- Code copied from a project without a compatible license.

## Building and testing

You need Go 1.26 or newer and [golangci-lint](https://golangci-lint.run/) v2.

```sh
go build ./cmd/hypervhound
gofmt -l .
go vet ./...
go test ./...
golangci-lint run ./...
```

`gofmt -l .` must print nothing. No Hyper-V host is needed: the tests use saved answers and fake servers.

The LDAP tests are skipped unless a domain controller is available. The header of [samba.sh](internal/directory/testdata/samba.sh) shows how to start one in Docker. GitHub runs them for every pull request, together with the race detector.

If you change the graph on purpose, update the expected files and check the difference before you commit it:

```sh
go test ./internal/graph -update
git diff internal/graph/testdata
```

## Code

- Add a test for new logic. A bug fix should come with a test that fails without it, if that is possible.
- Do not write a value that the host did not report. "Unknown" must not turn into `false`.
- Treat everything a guest reports as untrusted: limit its length and escape it before it gets into an LDAP filter.
- Do not share one WMI connection between goroutines, the answers can get mixed up.
- Do not add a login attempt that can run for many hosts at once. A wrong password must not lock the account.
- Add context to errors: `fmt.Errorf("query %s: %w", class, err)`. Passwords and hashes must not appear in them.
- Comment only what the code cannot say itself, such as an odd WMI answer or a bug in another project.

A change of nodes, relationships or properties also needs an update of `schema/schema.json`, its version and the page in `reference/`.

## Commits and pull requests

- Create a branch from `main`, for example `fix/empty-guest-name`.
- Put one finished change into a commit. It has to build and pass the tests.
- Write the title as in [Conventional Commits](https://www.conventionalcommits.org), up to 72 characters: `fix: skip the host entry when listing VMs`. Explain below it what was wrong and why you solved it this way.
- Say in the pull request what you tested and on which Windows version. If you could not test something, say that too.

Signed commits are welcome but not required.

By contributing you agree that your work is licensed under the [Apache License 2.0](LICENSE).
