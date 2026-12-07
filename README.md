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
- `cp .env.example .env`, and fill in the blank settings
- `cp compose.override.example.yaml compose.override.yaml`
- `mkdir -p DEV-VOLS/reports`
- `podman compose up --build --force-recreate`, then visit http://localhost:3000/as/login.html

Run that last command again to pick up code changes. Without `--force-recreate`, podman-compose rebuilds the images but keeps running the old containers.

NOTE for local development: connecting to the UO ArchivesSpace API requires being on the VPN.

### Container deployment:
See [docs/production.md](docs/production.md).

### Production:
Production is currently using a version that is not containerized.
1. `go build`
2. scp the executable and any static files to the server
3. if needed, edit /etc/aspace-pub.env
4. `sudo systemctl stop aspace-pub`
5. move executable to /usr/local/aspace-pub
6. move static files to the appropriate place in /usr/local/aspace-pub
7. `sudo systemctl start aspace-pub`

logging: `journalctl -fu aspace-pub`

NOTE this service is only reachable from campus or while on the VPN.


