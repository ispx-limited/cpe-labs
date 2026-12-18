# XMPP Connection Requests

TR-069 Annex K. A device that no HTTP request can reach, behind NAT or a firewall, holds a session open to an XMPP server instead, and the ACS asks for a connection request over that session. The simulator has the device's half: an XMPP client that logs in with the account the ACS writes and answers the request.

It needs no flag. A profile that models `XMPP.Connection.{i}` and `ManagementServer.ConnReqXMPPConnection` gets a client, and the client does nothing until the ACS configures it. `example-sagemcom-fast5599` models one connection.

## What the ACS writes

| Parameter | Meaning |
| --- | --- |
| `XMPP.Connection.{i}.Username`, `Password` | The account to log in with |
| `XMPP.Connection.{i}.Domain` | The XMPP domain. The simulator connects to it by name on port 5222 |
| `XMPP.Connection.{i}.Resource` | The resource to bind. Empty binds `cpe` |
| `XMPP.Connection.{i}.Enable` | Nothing happens until this is true |
| `ManagementServer.ConnReqXMPPConnection` | The connection to use, as a path: `Device.XMPP.Connection.1` |
| `ManagementServer.ConnReqAllowedJabberIDs` | Who may ask. Empty allows anyone the server lets through |

The client starts when the referenced connection is enabled with a username and a domain, and restarts when any of these change.

## What the device reports

Once logged in and bound, the client writes the bound Jabber ID to `XMPP.Connection.{i}.JabberID` and to `ManagementServer.ConnReqJabberID`, and sets `XMPP.Connection.{i}.Status` to `Enabled`. `ConnReqJabberID` is what an ACS reads to know it can ask over XMPP; like any other value it reaches the ACS at the next Inform or read.

When the session ends, or the connection is disabled, `Status` returns to `Disabled` and `ConnReqJabberID` is emptied. A session that ends on its own is reopened after five seconds, which is also how a login with a wrong password behaves: it is refused, nothing is reported, and it is tried again, since the ACS may be about to correct it.

## The connection request

The ACS sends an IQ of type `get` carrying a `connectionRequest` element in the namespace `urn:broadband-forum-org:cwmp:xmppConnReq-1-0`, with the connection request username and password inside it. The client checks them against the same credential the HTTP listener uses (the profile's `connectionRequest` block):

- The right credential is answered with an empty `result`, and the device opens a session whose Inform carries `6 CONNECTION REQUEST`.
- The wrong credential is answered with an `error` of `not-authorized`, and no session is opened.
- A sender not in `ConnReqAllowedJabberIDs`, when that list is set, is answered `service-unavailable`. An entry without a resource allows every resource of that account.

## What it speaks

One client stream (RFC 6120), STARTTLS when the server offers it, SASL PLAIN, resource binding, and answers to XEP-0199 pings. It accepts whatever certificate the server presents: this is a lab simulator, and a test of certificate handling needs a real client. A server that offers only SCRAM is not supported.
