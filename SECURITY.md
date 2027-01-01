# Security

## Supported versions

Only the latest release gets security fixes.

## Report a problem

Please do not open a public issue. Use
[private reporting](https://github.com/Ali-CeW/Demu/security/advisories/new) on GitHub and describe the version, the steps
and the possible damage. Do not include real passwords or serial numbers.

We confirm your report, keep you informed and name you in the release notes if you like.

Especially important to us:

- a way to change a locked or wrong disk, or to skip the confirmation
- access to the local server of the program from another program, user or website
- running code with administrator rights through ISO files, downloads, settings or printers
- passwords that stay in a place where they can be read

## Known limits

- The program runs as administrator, and so does everything it starts.
- An ISO that you add yourself is not checked against a known checksum. Use files from a source you trust.
- The Windows answer file contains the password in encoded form until the first start, see the
  [README](README.md#safety).
