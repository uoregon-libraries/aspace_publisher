AspacePublisher
=======

ApacePublisher is small server built with the Golang Echo framework that automates pushing metadata from ArchivesSpace to other services, currently ArchivesWest, OCLC, and Alma. Future workflows may include OregonDigital.

### Usage
Before starting any workflow, you must be on the uoregon vpn. Log in using Aspace credentials at /as/login.html. If at some point your session has expired, it will notify you to log in again.
Most of the workflows are available at /launch.html. The form asks for the Aspace resource id; upon submitting the system will return metadata for the resource (in order to confirm the resource is the correct one) and a list of operations:
- Validate EAD at Archives West
- Create/Update EAD at Archives West
- Validate MARC at OCLC
- Create/Update MARC at OCLC
- Create/Update Alma record at Ex Libris

After submitting the operations form, the system will generate a filename and display a link; this is a report which will hold any data the system records while running the workflow. The presence of the link does not necessarily indicate that the report exists yet or that the workflow has finished; most of the workflows should not take longer than a minute or so. This is not true of the Alma workflows; while most of the work should complete fairly quickly, if a new bib is being linked to the NZ or there are a large quantity of top containers, this will take awhile. To see whether or not an Alma workflow is still in progress, you can go to /riverui/jobs. If you need to go back and view older reports, the list of reports that are still available for viewing can be found at /reportlist.

A second set of workflows that begin with a top container can be started from /launch_tc.html:
- Update ils ids in the Aspace record
- Create/update boundwith records in Alma.

An additional separate workflow for creating digital objects can be started by uploading a json file at /as/do.html. See the wiki page for additional information regarding this workflow.

### Local development

- clone repo
- `cp .env.example .env`, review *everything*, and at a minimum fill in the
  blank settings
- `cp compose.override.example.yaml compose.override.yaml`, review this
  carefully, but for dev it will often just work as-is
- `mkdir -p DEV-VOLS/reports`
- `podman compose up -d --build`, then visit
  <http://localhost:3000/as/login.html>. To use a different host or port, change
  `PUBLIC_HOST` or `PUBLIC_PORT` in `.env`, and run that command again.

The containers use your checkout directly, and compile it when they start.
After changing code:

- `podman compose restart web workers`
- `podman compose logs --tail 20 web workers` to check on it. If the code
  doesn't compile, the error is there, and the container stays stopped until
  you fix it and restart again.

Restarting `workers` cuts off any job it's running, so check /riverui/jobs
first if you've started one.

If you change anything in `docker/` or the compose files, use `podman compose
up -d --build --force-recreate` instead.

Because production *doesn't* mount your code, and `.dockerignore` acts as an
allow-list, it's easy to miss adding a new package until you build the prod
image. So it's good to verify that it still builds, e.g.:

- `podman build --build-context git=.git -f docker/Dockerfile-app .`

NOTE for local development: connecting to the UO ArchivesSpace API requires
being on the VPN.

In development, you can use the "mocks" service in your override (the `include`
line in the example override does this). If you do, all external requests go
through "mocks". Reads are passed to the real services, but writes get
"blocked" and responded to exclusively by the "mocks" service. You can see a
report of what "mocks" did at <http://localhost:3001>. **If you don't use
"mocks", you're changing real records.** See [docs/mocks.md](docs/mocks.md).

### Production

Production runs the same container stack as development, as a systemd user
service under rootless podman. See [docs/production.md](docs/production.md) for
setup, upgrades, and logs.
