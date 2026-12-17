# T011 trust boundaries

Treat monitor authors, alias input, stream messages, DNS answers and fixture responses as untrusted. Restrict tests to synthetic fixtures. An operator controlling local configuration and the agent trust bundle is trusted to authorize exact endpoints. A compromised agent can lie about checks assigned to it; mTLS authenticates a principal, not a measurement. No customer deployment is approved.

- Console → API: verified membership, admin-only identity and binding mutations, owner-scoped reads, no cached or logged enrollment secrets. Audit actions, not payloads.
- Agent → control plane: server-authenticated enrollment, hashed one-use grant, proof of private key possession, short-lived client identity, rotation overlap, authoritative revocation including live sessions. Do not trust message-supplied ownership. Bound streams, message sizes, deadlines and receive queues.
- Control plane → agent: opaque alias and time budget only. Local read-only policy and independent egress controls are mandatory. No proxy, redirects, arbitrary request bodies, credentials, shell or unrestricted host input. Reject special destinations and mixed DNS results; pin an approved address and preserve TLS name verification.
- Agent → storage: no direct access. Validate typed outcome, authority, expiration and uniqueness before committing. Retry confirmation only. Never persist response bodies, headers, private URLs, raw errors or client keys centrally.
- Availability: bound enrollment, jobs, results and workers. On disconnect use server time and missing-data status. Fail closed on ambiguous identity, unavailable storage or disabled migrations. Keep production signing keys and cloud credentials out of the lab.

Residual risks: loss of local state may require re-enrollment, stolen current credentials require immediate revocation, and partitioned agents cannot be instantly stopped mid-request. Bound in-flight work, reject subsequent commits, and use operator network controls. Review key custody, policy, costs, audit retention and live enforcement separately before any exposure.
