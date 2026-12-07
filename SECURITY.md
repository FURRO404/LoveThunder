# Security Policy

## Supported versions

Only the latest release gets fixes.

## Reporting a vulnerability

Please do **not** open a public issue. Use GitHub's private vulnerability reporting
(**Security** tab > **Report a vulnerability**) on this repository. Include the version
(`lovethunder -version`), your OS, and steps to reproduce. We aim to answer within 7 days.

## Scope and design

Love Thunder controls a physical device, so these are security bugs:

- a web page, another user or a network host being able to send commands, change settings
  or read the config through the panel (it must only accept local, same-origin requests);
- output that can run without the cap, the time limit, or past STOP;
- secrets or personal data (tokens, IP addresses, nickname) leaking into logs, API answers or
  the redacted diagnostics;
- writing outside the user's config / state folders.

Running the panel on a non-loopback address with `-bind` is unsupported and warned about at start.
