#!/bin/sh
# Runs a domain controller with sample computers for the integration test.
# Made for a throwaway Debian container, started like this:
#
#   docker run --rm -d --name dc01 --hostname dc01 -p 127.0.0.1:389:389 -p 127.0.0.1:636:636 \
#     -v "$PWD/internal/directory/testdata:/setup:ro" debian:12-slim sh /setup/samba.sh
#   HYPERVHOUND_TEST_DC=127.0.0.1 go test ./internal/directory
set -eu

export DEBIAN_FRONTEND=noninteractive
apt-get update -qq
apt-get install -qq --no-install-recommends samba samba-ad-provision samba-dsdb-modules samba-vfs-modules winbind ldb-tools >/dev/null

rm -f /etc/samba/smb.conf
# posix:eadb keeps extended attributes in a file, the container has no right
# to write the real ones.
samba-tool domain provision --realm=CONTOSO.LOCAL --domain=CONTOSO --host-name=dc01 \
	--adminpass='Test-Passw0rd' --dns-backend=SAMBA_INTERNAL \
	--option='posix:eadb=/var/lib/samba/private/eadb.tdb' >/dev/null

samba-tool group add HyperV-Operators
cat >/tmp/sample.ldif <<'LDIF'
dn: CN=HV01,CN=Computers,DC=contoso,DC=local
objectClass: computer
sAMAccountName: HV01$
dNSHostName: HV01.contoso.local
userAccountControl: 4096

dn: CN=Microsoft Hyper-V,CN=HV01,CN=Computers,DC=contoso,DC=local
objectClass: serviceConnectionPoint

dn: CN=HV02,CN=Computers,DC=contoso,DC=local
objectClass: computer
sAMAccountName: HV02$
dNSHostName: HV02.contoso.local
userAccountControl: 4098

dn: CN=Microsoft Hyper-V,CN=HV02,CN=Computers,DC=contoso,DC=local
objectClass: serviceConnectionPoint

dn: CN=Windows Virtual Machine,CN=DC01,OU=Domain Controllers,DC=contoso,DC=local
objectClass: serviceConnectionPoint
LDIF
ldbadd -H /var/lib/samba/private/sam.ldb /tmp/sample.ldif

exec samba --foreground --no-process-group
