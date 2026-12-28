# ADR 0026: The app goes to the home address by itself, once it has proved who it is

Status: accepted · 2026-11-07

## Context

At home the server is one hop away, and backups run at full speed. So the app should try
the home address first at every start, and fall back to the remote one. So far the app went home only
when told to, and a test said so: `it never goes home by itself`.

That rule had a reason. A home address is usually plain HTTP on a private range, such as
`http://192.168.1.5:8044`. The same address exists on countless other networks. Asking whether
something answers there is harmless, but the app would then send its session token to it: anyone on
a café's Wi-Fi who answers at that address would get the session.

Another photo app solves this by asking for the Wi-Fi name, which on Android needs the location permission.

## Decision

- **The address has to prove it is this server.** The app gets a key over its signed-in connection,
  once. To check an address it sends a random text to `/server/proof` and compares the HMAC. No token
  goes out, and nothing a listener can reuse: the next text is another one.
- **At every start, and whenever the app comes back, it asks both addresses at once.** Home wins if it
  proves itself. So a person away from home waits for nobody's timeout.
- **A tap on the address chip decides until the app is next opened.** The person chose, so the proof
  is not asked for, as before: it may be an older server. If the chosen address is away, the other
  takes over, and home still needs its proof for that. No setting was added: the chip is the setting.
- **No key, no automatic home.** An older server has no proof to give. The app stays on the remote
  address, and the chip still works.

## Consequences

- Someone who can reach the real server and also stands on the network can relay the question and the
  answer, and then read the session, because the home address is plain HTTP. That is the exposure a
  person already accepts by using a plain address at home, and it takes a targeted attacker. HTTPS
  at home would close it.
- All users of a server share the key. A signed-in user could imitate the server to another user of
  it, on a network they both use. Nobody else can.

## Later (2026-11-07): which address is which, and which goes first

The owner signed in with a home address, and the app kept it as the remote one, so away from home
nothing worked. And on mobile data the app still asked the home address, waiting for its timeout.

- **The app tells a home address by its look**: private IPv4 ranges, `localhost`, `.local`, `.lan`,
  `.home.arpa`, single names like `nas`, and local IPv6. A Tailscale address (100.64/10, `*.ts.net`)
  works from anywhere, so it counts as remote. Signed in at a home address, that address is the home
  one; a home address typed into the remote field is moved to the home field if that is empty.
- **The server says its public address**, with the proof key (`/server/home-key`, signed in only):
  `KEPT_PUBLIC_URL`, already in every share link. An app whose only address is a home one takes it as
  the remote one. Without it, the home address stands in for both, as before.
- **An order, kept on the phone**: automatic (home first on Wi-Fi or cable; on mobile data the home
  address is not asked at all), home first, or remote first (home only when remote does not answer).
  The chip still decides until the app reopens. If the phone cannot tell its network, it is taken as
  Wi-Fi: asking home costs a moment at most.
- When the home and the remote address are the same, it is the address signed in at: it needs no
  proof, exactly as the remote address never did.

## Later (2026-12-13): the tap ends, and the only address is asked too

The review before the release found two ways around the proof. A tap on *At home* took the proof away until the app
was next opened, which on a phone can be days later and in another place. And someone whose only address is the home
one was never asked for a proof: on any network with a device at that address, the app sent it the session, and a
refusal from there ended the session and showed the sign-in page with that address in it.

- **The tap says which address, not who is there.** Once the app has the key, every home address proves itself, also
  a chosen one and an only one. Without a key (an older server, or right after signing in) it works as before.
- **A choice ends** when the app was away for more than a minute.
- **An address that cannot prove itself gets nothing**: no token, no request. The app says Offline, and asks again.
- **A refusal from a home address that has not proved itself does not sign anyone out.**
- A server that was installed anew has another key, so an app that knows it by its home address only stays offline
  until the person signs out and in again. The help page says so.


## Later (2026-12-27): the first yes is enough

The owner: "it opens Tailscale by itself, then it turns and turns until I leave the app and come back; then it is connected at once." Tried
with the real Tailscale app on an emulator, a small Headscale server and a relay in between. No single thing kept it from connecting; five took
their time one after another, and opening the app again went round all of them:

- Both addresses were asked at once, but the answer of the one waited for the silence of the other: one and a half seconds each time, six when
  the server had been away. At home that was also longer than Tailscale is waited with, so it was **turned on at home for nothing**.
- An answer that came after a second and a half was thrown away, and the next question went out up to fifteen seconds later.
- Tailscale was asked for once on each network, and not within thirty seconds of the last time. A phone keeps its mobile network for days: with
  Tailscale off again, the app never asked a second time.
- What the pages had asked the old way was waited for, twenty seconds and more, and where the way changed quickly nobody told them to ask again.
- A picture that could not be had meanwhile stayed empty until one left the page.

So now:

- **A yes of the address that goes first is enough.** A yes of the other one leaves the first a second and a half from the beginning.
- **A yes always counts, however late.** A no is old once a yes was heard since it was asked. After a change of network a question goes out each
  second, eight of them, each with six seconds, and none waits for the one before. Then every three seconds for a minute, then every fifteen.
- **Tailscale may be asked for again** each time the app is opened, if it had come up the last time. Turned off while the app is on screen it
  stays off: that is the person's. If it never came up (its consent was refused), it is still once for each network.
- **What was asked the old way is asked again the new way**, if it only asks (GET) and no answer has begun. A change (POST and the rest) is never
  sent twice. Where nobody has proved to be the server nothing is asked again, and the page shows what is on the phone.
- The pages load again whenever the way is another one, also if nobody saw it break; pictures that failed are asked for again.

What it brought, from opening the app to the first page from the server, on the emulator: another Wi-Fi 13.1 → 4.8 s, mobile data 15 → 5.7 s, the
second time on the same mobile network never → 1.6 s. A tunnel that carries nothing for 22 seconds: the pages came 3.7 s after the server was
first heard, now half a second. What is left is Tailscale's own way to the server. Not tried: a phone of a maker that holds back apps in the background.
