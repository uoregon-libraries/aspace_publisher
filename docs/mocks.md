# Mocked writes

In development, a "mocks" service intercepts all external requests. Reads get
delegated to the real ArchivesSpace, Alma, OCLC and Archives West. Writes are
handled entirely by the internal service.

The mocks are somewhat experimental. Everything in `mocks/*` is AI generated,
and it's all based on public knowledge / third-party documentation, so (a) it
could give an incorrect response, and (b) it's possible some pieces are let
through that shouldn't be, or vice-versa. This is far better than risking
letting every write through, and it's the only way to do any testing in
development right now, but be aware that there are risks.

The main app's code doesn't know about mocking, it just takes the mock URLs.

## Turning it on and off

The development compose override example simply contains an "include". Refer to
the example if you need to add it manually.

You'll still need `.env` to have real URLs and credentials: with mocks, they
get used when needed, and without mocks, you need them for any kind of testing.

To check which way a running stack is set up:

```bash
podman compose exec web printenv ALMA_URL
```

If that says `http://mocks/...`, writes are mocked.

## Seeing what would have been sent

<http://localhost:3001> (or whatever you set `MOCKS_PORT` to) lists every
write, with exactly what the app sent and what it got back. `podman compose
logs mocks` has a line for every request.

Later reads see earlier writes: publish a new record to OCLC, aspace will
*appear* to have the new OCLC number, and you can then mock-publish it to Alma.

Write-cache is kept in memory. Service restart will fry it.

Made-up IDs are easy to spot: Alma's end in `0000`, OCLC's are ten digits
starting with `99`, and ArchivesSpace's are over 900000000.

## What still gets through

- Every `GET`, except for Archives West's tools. Those are PHP pages, so
  there's no telling what a `GET` might do, and the app doesn't use any.
- Five kinds of `POST` that don't change any records:
  - logging in to ArchivesSpace
  - logging in to Archives West
  - getting an OCLC access token
  - validating a record with OCLC
  - validating an EAD with Archives West

If it isn't already in `mocks`, you get a 501, to ensure nothing is going
through to the real app implicitly.

Reads need everything they'd normally need: real credentials, and the VPN for
ArchivesSpace. An Alma API key can be limited to read-only access, and with
mocks on that's all you need.

## What the mocks can't tell you

A write that works here can still fail for real. The mocks check that a request
makes sense, that the record being changed exists, and (for ArchivesSpace) that
nobody else has changed it. They don't know about:

- Validation rules, like required fields, duplicate barcodes, or bad MARC
- Permissions and rate limits
- Whether `LINK_TO_NETWORK_SET` and `LINK_TO_NETWORK_JOB` are right. The app
  gets placeholders for these.
- Failed or slow Alma jobs. Mocked jobs always succeed right away.

Searches, lists of holdings, and the EAD and MARC exports from ArchivesSpace
come straight from the real service, so they won't show mocked changes.

## Where the responses come from

| Service | Source |
| --- | --- |
| ArchivesSpace | [Its source code](https://github.com/archivesspace/archivesspace/tree/master/backend/app) |
| Alma | Ex Libris's OpenAPI specs for [bibs](https://developers.exlibrisgroup.com/alma/apis/bibs/) and [configuration](https://developers.exlibrisgroup.com/alma/apis/conf/) |
| OCLC | [The WorldCat Metadata API 2.0 spec](https://developer.api.oclc.org/wc-metadata-v2) |
| Archives West | No documentation. The markup is from the saved validation pages in `fixtures/`, and the wording after an upload is made up. |

Two things in Alma aren't documented well enough to be sure of:

- `GET /bibs?holdings_id=`: the spec says this returns a `<bibs>` list, but the
  app only understands a single `<bib>`. The mocks return a single one for bibs
  they've changed. Real bibs come from Alma, so they show what it really does.
- `GET /items?item_barcode=` isn't in the spec at all. For mocked items, the
  answer looks like the one for a normal item lookup.

## Changing the mocks

They're a separate Go program in `mocks/`, using only the standard library.

- `cd mocks && go test ./...`
- `podman compose up -d --build mocks`

`upstream.go` is the only file that talks to real services. It can only send a
`GET`, or one of the `POST`s listed in `safePosts`, so think hard before adding
to that list.
