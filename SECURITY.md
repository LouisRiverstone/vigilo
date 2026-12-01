# Security policy

## Supported versions

vigilo is pre-1.0. Security fixes go into the latest release only.

## Reporting a vulnerability

Please do not open a public issue. Report it privately through GitHub: **Security → Report a vulnerability** on the [repository page](https://github.com/LouisRiverstone/vigilo/security/advisories/new).

Include the vigilo version, the cache you use for locks, a minimal reproduction, and what an attacker could do with it. You will get an answer within a few days, and a fix or a clear decision after that.

## What counts

- A way to make `Exec`, `Command` or `Job` run something other than what the schedule defines.
- A lock that lets a task run on two servers, or keeps running tasks blocked, without a crash or cache fault.
- Output files written outside the path a task was given.

`Shell` runs its script with the system shell by design: treat its argument like code, and never build it from untrusted input. Anyone who can write to your lock cache can pause the scheduler or block tasks: treat cache access like database access.
