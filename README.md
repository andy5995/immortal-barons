# Immortal Barons

Immortal Barons is a turn-based strategy game for the terminal. You rule
a barony in a ruined, post-apocalyptic world. You buy land, feed your
people, build an army, and fight rival empires. The goal is to have the
highest net worth when the game ends, or to conquer everyone else.

The game is written in Go. It is an independent remake, inspired by the
1990s BBS door game *Barren Realms Elite*. See [Heritage](#heritage) below.

> **Early release.** The game is playable and inter-BBS (IBBS) league play
> works. A [seven-board
> league](https://github.com/andy5995/immortal-barons/discussions/265) is
> running now as a live test, across boards run by several operators. It is a
> test rather than a real game: everyone taking part knows more live play is
> wanted before a real one begins.

## Status

Immortal Barons is a persistent, multi-user BBS door game: each caller has a
lasting empire in one shared world; you play your turns, and other barons act
on their own turns. The game runs locally or as a native BBS door.

The core game is playable — economy, military and war, covert operations,
diplomacy, and messaging all work. Leagues and inter-BBS play are built as well:
boards trade packets, and barons attack, message, and buy from an ally's market
across planets.

Most of the game's numbers are read from the original's own program rather than
guessed:

- region income
- the coastal support curve
- unit costs and the specialization modifiers
- industrial output and the unit pool
- the crown tax
- the whole technology system

Those are fixed — changing one would mean the
game stops matching the original. The rest are tuning values, and changes to
them from here should be small.

Learn more, follow progress, or get involved:

- [Website](https://andy5995.github.io/immortal-barons/)
- [Screenshots](https://andy5995.github.io/immortal-barons/screenshots/)
- [Issue tracker](https://github.com/andy5995/immortal-barons/issues)
- [Discussions](https://github.com/andy5995/immortal-barons/discussions)
- [Discord channel on the Lazarus Project server](https://discord.gg/weAEgZ2re6)

We strongly recommend reading the [FAQ](docs/faq.md) first.

## Where to play

You do not need to download or install the game to play it. It runs on the board
or the server you connect to. You can play on a BBS, or over SSH.

### On a BBS

Some boards run Immortal Barons as a door game. Connect with your usual BBS
client. [Boards hosting Immortal
Barons](https://github.com/andy5995/immortal-barons/discussions/132) lists them,
and is where you can list your own board.

#### InterPlanetary news and scores from live-testing

* [ConstructiveChaos BBS](https://conchaos.synchro.net/doors.html?id=imbarons)
* [Tentacle BBS](https://tentaclebbs.com/doors/ibarons)

### Over SSH

A public server runs the game over SSH. It signs you in with an SSH key, not a
password. Your existing key works. If you do not have one, make one first:

```
ssh-keygen -t ed25519
```

Press Enter when it asks where to save the key. ssh looks for the key under that
default name. If you save it somewhere else, name it when you connect, with
`-i ~/.ssh/yourkey`.

Then connect:

```
ssh -p 2222 yourname@85.119.83.118
```

Use any name you like. That name is your account on the server. The first time
you play, the game asks you to name your realm, and that is the name other
barons see.

The first time you connect, the server saves the key you used and links it to
the name you chose. After that, only that key can log in under that name.

To avoid typing the address, port, name and key each time, put them in your SSH
config file:

| File | System |
| --- | --- |
| `~/.ssh/config` | Linux, macOS and the BSDs |
| `C:\Users\<you>\.ssh\config` | Windows |

Add this to it:

```
Host barons
    HostName 85.119.83.118
    Port 2222
    User yourname
    IdentityFile ~/.ssh/id_ed25519
```

Change the `IdentityFile` line if your key has another name. Then connect with
`ssh barons`.

If you prefer a graphical client, set the host to `85.119.83.118`, the port to
`2222`, and the user name to the name you want.
[PuTTY](https://putty.software/) lets you point it at a key file.
[SyncTERM](https://syncterm.bbsdev.net/) keeps a key of its own and uses it for
you, so there is no file to choose.

Keep your key. The server ties your name to the first key it sees, so a new key
means a new name and a new realm.

The server runs [DeuceGate](https://deucegate.bbsdev.net/), which starts the game
as soon as you log in.

## Running

The game plays locally in your terminal or as a native BBS door. Once you have
the `immortal-barons` binary — download it (see below) or build it from source —
play locally:

```
./immortal-barons -local
```

On Windows the binary is `immortal-barons.exe`. Run it as `immortal-barons -local`
from Command Prompt, or `./immortal-barons -local` from PowerShell. From a source
checkout you can also run it without building first with
`go run ./cmd/immortal-barons -local`.

Run `immortal-barons -help` (or `-h`) to see all the command-line options; the
[Command Reference](docs/command-reference.md) explains every option in one
place. To run the game as a native BBS door instead, see "Running as a BBS door"
below.

## Download

Tagged releases and development snapshots are on the
[releases page](https://github.com/andy5995/immortal-barons/releases). Builds
are provided for Windows, Linux, and macOS.

See [Download](docs/download.md) for which file to pick, and what to expect the
first time you run it.

This repository is also a Homebrew tap, for macOS and Linuxbrew. See
[Download](docs/download.md#install-with-homebrew) for how to install from it.

To build from source instead, see below.

## Build

You need Go 1.26.4 or newer. The game builds anywhere Go does — Linux, macOS,
Windows, and the BSDs.

Install Go from <https://go.dev/doc/install>, which has current instructions for
every platform. Your package manager may have Go as well, but check the version
first: some distributions ship one older than 1.26.4.

```
go build ./cmd/immortal-barons
```

This produces the `immortal-barons` program. See "Running" above to start the
game.

The [Sysop Panel](docs/sysop-panel.md), `ib-sysop`, is built with its own
command. On Linux and macOS it needs extra packages, which that page lists.

```
go build -C cmd/ib-sysop -buildmode=pie -o ../..
```

## Character set

See the [Character Set guide](docs/charset.md)
for how to choose between CP437 and UTF-8.

## Running as a BBS door

Immortal Barons can run as a native door under BBS software on any platform Go
supports. Callers share one persistent world, each empire saved between calls
and keyed by its BBS handle, and several nodes can play at the same time.

The [Door Setup guide](docs/door-setup.md)
covers registering the door, the dropfile, daily maintenance
(`immortal-barons -maint`) and starting a fresh game (`immortal-barons -reset`).
[Inter-BBS Leagues](docs/inter-bbs.md)
covers linking your board to others.

## How to play

See the [player's guide](docs/playing.md).

## Heritage

Immortal Barons is a tribute to *Barren Realms Elite*, created by Mehul
Patel and now owned by [John Dailey Software](https://www.johndaileysoftware.com/).
This project shares that game's ideas and feel, but it does not use any of its
code or artwork, and its prose is its own.
Game rules and mechanics are not covered by copyright, so this is a fresh
implementation of the concept. It is not affiliated with or endorsed by the
current or past owner(s) of *Barren Realms Elite*.

## Tools

Immortal Barons is made with these open-source tools:

- The title banner uses the "ANSI Shadow" FIGlet font, rendered with
  [figlet](https://github.com/damienbutt/figlet) (a Go version of the classic
  tool).
- ANSI art is previewed by rendering it to a PNG image:
  [ansilove](https://www.ansilove.org/) for 16-color CP437 pieces, and
  [textimg](https://github.com/jiro4989/textimg) for 256-color / UTF-8 art
  like the title splash.
- The documentation is translated with [po4a](https://po4a.org/).

## How it is written

Much of Immortal Barons is written by an LLM (Claude, made by Anthropic) at
Andy Alt's direction. If you find code here that looks like it came from another
person or project, please open an issue. Where that code's license allows it, we
will add the credit. Where it does not, we will rewrite the code.

## License

Free software under the [MIT License](LICENSE).

## Related Realms

* [Medusa's Barren Realms Elite (BRE) Discord](https://discord.gg/5wTZpstcjM)
* [X-Bit BBS](https://x-bit.org/info/)
* [LibreGaming](https://libregaming.org/)
* [Tentacle BBS](https://tentaclebbs.com/)
* [Starship Junkyard](https://www.starshipjunkyard.com)
