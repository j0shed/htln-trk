# htln-trk

htln-trk is the Hotline 2.0 tracker service: a standalone Hotline tracker
(HTRK v1/v2) and tracker-of-trackers aggregator. It is product three of the
four Hotline 2.0 products: the web client, htln and its service modules, the
tracker service, and the identity server.

It is a standalone server, not a module inside htln. It runs as its own
process, owns its own SQLite store, and serves the tracker on TCP 5498
(listing) and UDP 5499 (registration), plus an HTTP API and a search page.
htln service modules can register themselves with it, and the web client
reads listings from it. That is the only connection between the tracker
service and htln.

In v1, the only protocol adapter is Hotline (HTRK). Later versions add
per-protocol mini mods (adapters) for KDX, Carracho, GameSpy, BBS, and
others, each fetching and normalizing listings for its protocol into the
shared aggregator core. The core never parses wire bytes itself.

## Based on Magnetron

htln-trk is based on Magnetron by Ben Abernathy, MIT License, Copyright
2023 Ben Abernathy. Magnetron is a modern, cross-platform implementation
of the Hotline tracker protocol, written in Go. Source:
https://github.com/benabernathy/magnetron

The vendored code keeps Magnetron's MIT LICENSE.txt. What changed from
Magnetron in the first adaptation:

- Module renamed from `magnetron` to `github.com/j0shed/htln-trk`.
- Binary renamed from `magnetron` to `htln-trk`. Version reset to 0.1.0.
- Default config static header renamed to "htln-trk Static Servers".
- Docker image, Makefile targets, and volume paths renamed to htln-trk.

What is planned on top of Magnetron, and not yet built:

- Search page at htln.fyi (server directory plus tracker directory).
  The HTTP API already serves everything the page needs.
- Per-protocol adapters (KDX, Carracho, GameSpy, BBS) as mini mods.
- HTRK v3 (TLV records, search, paging, HMAC registration) after v1
  is live.

## What v1 added (2026-12-08)

- HTTP API in the v3 shape: `GET /api/v1/servers` (search `q`,
  `protocol`, `online`, `page`, `limit`), `GET /api/v1/servers/{addr}`,
  `GET /api/v1/servers/{addr}/info` (empty in v1), `GET
  /api/v1/trackers`, `GET /api/v1/tracker/info`, `GET
  /api/v1/tracker/stats`, `GET /api/v1/health`. Envelope is `{data,
  error}`. The old `/api/trackers` shape is kept as a back-compat
  alias, so the web client Directory keeps working unchanged. The
  old Magnetron REST shapes are superseded and their routes are no
  longer registered.
- Liveness probing: a TRTP hello plus guest login probe before first
  listing, hourly recheck, delist after 3 consecutive failures. A
  server that has never answered a probe is never listed, in the HTRK
  listing or the HTTP API.
- BigRedH HTTP JSON source: servers.json plus live.json polled every
  15 minutes, merged with direct registrations, deduped by (protocol,
  host, port). BigRedH is a source, not a dependency: if it goes down,
  the last good list stays in SQLite.
- Aggregator core: normalized server record, dedupe (best entry wins,
  sources merged), search filter, tracker health records.

See `TRACKER_CODEBASE_NOTE_2026-12-08.md` in the Hotline 2.0 workspace
for the codebase decision, `BUILD_NOTE_2026-12-08-v1-api.md` for this
build, and the tracker service spec for the full design.

## Getting Started

Build with Go 1.27 or later:

```shell
go build -o htln-trk ./cmd/htln-trk
```

Generate a default configuration:

```shell
htln-trk config init config.yml
```

The default config listens for listing queries on TCP 5498
(`ClientHost`) and for registrations on UDP 5499 (`ServerHost`).
Server entries expire after 10 minutes without a heartbeat
(`ServerExpiration`).

Start the tracker:

```shell
htln-trk serve config.yml
```

## Configuration

See the Magnetron README sections below for the full configuration
reference, password setup, Docker deployment, and the REST API.
The paths and binary name in those sections read `magnetron`; in
htln-trk they are `htln-trk`.

## Credits

- Magnetron by Ben Abernathy, MIT License. The Hotline tracker
  implementation htln-trk is built on. Source:
  https://github.com/benabernathy/magnetron
- Hotline tracker protocol: HTRK v1/v2/v3 specs by fogWraith, in
  the fogWraith/Hotline repo (no LICENSE file found, studied as
  documentation). BigRedH aggregator (github.com/Big-Red-H/bigredh,
  no LICENSE file found, behavior studied only).
- htln (the Hotline 2.0 server core) by Joshua Shear, MIT License.
  Source: https://github.com/j0shed/htln

---

The original Magnetron README follows below, with `magnetron`
renamed to `htln-trk` where it refers to the binary or config.
_____
htln-trk is a modern, cross-platform implementation of the Hotline tracker
protocol. It is written in Golang.

The goal of htln-trk is to provide flexibility for those who wish to provide
trackers for Hotline servers. htln-trk can run on any platform that Golang supports.
Examples include Windows, Linux (x86 & arm), Raspberry Pi, and MacOs (x86 and arm). 

Without Hotline trackers, it is very difficult to locate Hotline servers. The original
tracker was created to allow those with dynamic IPs to easily advertise their local Hotline
server. htln-trk aims to keep this aspect of the community alive by helping "future proof"
a critical, and often overlooked aspect of the Hotline community.

There are alternative trackers out there, such as the excellent Pitbull tracker, however
implementing a tracker in Golang provides much more flexibility. Flexibility will help maintain
and perhaps even grow the community.

## Getting Started
____

htln-trk provides prebuilt binaries and Docker images. YOu can find more information about how
to use the Docker images later on in the readme. 

### Building
A Makefile is provided for your convenience, although Make is not required.
You can build htln-trk by running the following command.
```shell
make all
```

Alternatively you build the application by running the following command.
```shell
go build cmd/htln-trk/main.go -o htln-trk 
```

### Configuration
In order to run, htln-trk requires a configuration file. The default configuration
provided by the application should be considered the minimal set of configuration
required to serve as a tracker. To generate a configuration file with default values,
run the following command.

```shell
htln-trk config init config.yml
```

The previous command will tell htln-trk to write out the default configuration to a
file named `config.yml` in your current directory. As expected, providing a different
file name or path will cause the file to be written with the specified name or location.

#### Password Configuration
If you wish to require servers to use a password to register with your tracker, you'll 
then need to perform the following steps. htln-trk stores hashes of passwords so the 
plain text password is never stored locally. When the server connects and provides its 
password, htln-trk will hash the server-supplied password and check it against the
stored hash. If they match, then the server is registered. Otherwise, the server's 
information will not be registered with the tracker.

Like the configuration, htln-trk provides the ability to generate a default password
configuration file for you to start with. This is done by running the following command.

```shell
htln-trk password init passwords.yml
```

The previous command will tell htln-trk to write out the default password configuration to a
file named `passwords.yml` in your current directory. As expected, providing a different
file name or path will cause the file to be written with the specified name or location.

Then you'll need to update your htln-trk configuration file and make sure the following
fields are correct:

```yaml
EnablePasswords: true
PasswordFile: "./passwords.yml"
```
Next you'll need to open the `passwords.yml` file and set entries:

```yaml
PasswordEntries:
  - Name: "default1"
    Description: "default1's password is password"
    Password: "$2a$10$UiFV2qCHvXWeYbhk2LlqueKvQwPqJWTxuJAqUhuCLdz2F9fJr8dNG"
```

The `Name` and `Description` fields can be any value you want. They are there to help you
remember/selectively revoke passwords. The `Password` field is the string value of the 
hashed password. More details on how to generate this are provided later.

You may add as many entries as you like, for example:

```yaml
PasswordEntries:
  - Name: "default1"
    Description: "default1's password is password"
    Password: "$2a$10$UiFV2qCHvXWeYbhk2LlqueKvQwPqJWTxuJAqUhuCLdz2F9fJr8dNG"
  - Name: "default2"
    Description: "default2's password is password"
    Password: "$2a$10$UiFV2qCHvXWeYbhk2LlqueKvQwPqJWTxuJAqUhuCLdz2F9fJr8dNG"
```

The `Name` fields do not have to be unique, although their utility is questionable if there are duplicates...

htln-trk provides a convenience function for encrypting passwords. You can encrypt a password by running:

```shell
htln-trk password encrypt
```

Following the on-screen prompts will result in a hashed password. htln-trk can also check a provided
password against the password configuration file. You can do this by running the following command:

```shell
htln-trk password check passwords.yml
```

After you follow the on-screen prompts, Magentron will check the supplied password against the password
list and tell you if it is valid or not. This can be a handy debug tool. htln-trk can also perform a 
limited password configuration validation against a supplied password configuration file:

```shell
htln-trk validate passwords.yml
```

### Running htln-trk
___

htln-trk can be run by telling it to run the tracker and use a specified configuration
file. For example, you can use the following command to run the tracker.

```shell
htln-trk serve config.yml
```

htln-trk will then start up and listen for hotline server and client connections. 

### Building Docker Images
___
A basic Dockerfile can be found in this directory. It can also be built using the make command: 

```shell
make docker-build
```

### Prebuilt Docker Images
Prebuilt Docker images are available for linux (amd64 and arm64). They can be pulled by running the following command

```shell
docker pull benabernathy/htln-trk:latest
```

Note: If you are using Docker Desktop (e.g. on Windows), you'll need to replace `$(pwd)` with the fully qualified configuration directory path.

You can externalize htln-trk's configuration by mounting your host filesystem via a volume to the Docker container. To generate a default configuration, use the following command (assuming your desired host file system path is `conf`):

```shell
docker run --rm -v $(PWD)/conf:/usr/local/var/htln-trk benabernathy/htln-trk:latest "config" "init" "/usr/local/var/htln-trk/config.yml"
```

After you have run this command, the config file will now be in your `conf` directory. You'll most likely need to change the `ClientHost` and `ServerHost` values to:

```yaml
ClientHost: 0.0.0.0:5498
ServerHost: 0.0.0.0:5498
```

After making changes, you can re-run htln-trk with your new configuration, publishing the ports to your host:

```shell
docker run --name htln-trk --rm -v $(PWD)/conf:/usr/local/var/htln-trk -p 5499:5499/udp -p 5498:5498 benabernathy/htln-trk:latest
```

If you want to initialize the password configuration, you can run the follwoing command:

```shell
docker run --rm -v $(PWD)/conf:/usr/local/var/htln-trk benabernathy/htln-trk:latest "password" "init" "/usr/local/var/htln-trk/passwords.yml"
```

Note: The path to the passwords.yml file specified in the field `PasswordFile` in this case would be: `/usr/local/var/htln-trk/passwords.yml`

# Stuff for Nerds

## Reserved Registration Bytes

The server registration message contains two undocumented bytes (offset 6-7, directly after
the user count). Like the official Hotline tracker, htln-trk stores these bytes and relays them
unmodified to tracker clients and federated trackers. htln-trk does not interpret them; by
convention, servers that support TLS may use them to advertise their TLS port. The value is
also exposed as `reserved` in the REST API server documents.

