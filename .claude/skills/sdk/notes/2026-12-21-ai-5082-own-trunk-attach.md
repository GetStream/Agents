# A number on the customer's own SIP trunk can be attached

`POST /v1/phone/numbers/{e164}/attach` now accepts a number that was added to one of the
customer's own SIP trunks. Before, it refused it with a 400.

`AttachedNumber` has two new optional fields. They are set only for a number on the customer's
own SIP trunk:

- `sip_username` (string): the username that the customer's carrier uses to answer the digest
  challenge of the Stream trunk.
- `sip_password` (string): the password for that challenge. It is a secret. Do not log it.
  Only the attach that attaches the number returns it. A repeated attach of an attached
  number, and the list of numbers, do not return it.

The customer sets their carrier to send the number's calls to `sip_uri`, with these credentials.

Add the two fields to `AttachedNumber` in each SDK. No new operation.
