# Security policy

Use GitHub's private vulnerability reporting for findings affecting evmkit. If private reporting is unavailable, contact the repository owner privately to arrange a report. Include the affected revision, impact, and reproduction using a disposable test key and local chain. Omit production credentials, signed transactions, and account balances.

The current development branch receives fixes. Supported release versions will be listed here once releases are available.

evmkit trusts configured RPC endpoints for chain state. A simulation can become stale before inclusion. Keep private keys in the signer and use durable signed-transaction storage when recovering payments across restarts.
