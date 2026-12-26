# Security policy

Report vulnerabilities privately through GitHub's
[private vulnerability reporting](https://github.com/happyx94/synapse-admin-go/security/advisories/new). Don't open a
public issue.

In scope: the admin access token sent to the wrong host or leaked into logs and error messages, unsafe handling of
server responses, path escaping bugs that send a request to a different endpoint than the one called. Vulnerabilities
in Synapse itself go to the Synapse project.

Only the latest release gets fixes.
