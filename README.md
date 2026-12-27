<div align="center">
  <h1>Reedwing</h1>

  <p>
    <strong>A music addon you host yourself.</strong><br>
    It gives your music player songs to find, browse and play.
  </p>

  <p>
    <a href="#start-it">Start it</a> ·
    <a href="#share-it">Share it</a> ·
    <a href="#update-it">Update it</a> ·
    <a href="#settings">Settings</a> ·
    <a href="#use-a-youtube-account">YouTube account</a> ·
    <a href="#lossless-from-tidal">Lossless</a> ·
    <a href="#how-it-works">How it works</a> ·
    <a href="docs/API.md">API</a>
  </p>
</div>

- **More than playback.** Search, artist and album pages, charts, moods, radio, lyrics,
  playlist import, podcasts and live stations.
- **One command to start.** Docker is the only thing you install.
- **Quick.** The next song in your queue is ready before you need it.
- **Jump anywhere in a song,** even while it is still loading.
- **One API key per person.** Family and friends get their own, which you can switch off.
- **Private.** It answers only your computer until you change that, and never records who plays what.
- **Safe to update.** An update that breaks playback undoes itself.

Reedwing holds no music. It puts together open-source tools that already exist, such as
Lavalink, yt-dlp and hifi-api.

> [!CAUTION]
> Read this before you start. It goes for every service Reedwing uses: YouTube, YouTube Music,
> SoundCloud, Tidal, SponsorBlock and Radio Browser.
>
> - **For your own personal, non-commercial listening only.** Don't sell access to it. It is not
>   made for piracy, so don't use it to copy or pass on music, and only download what you are
>   allowed to keep.
> - **Use only your own accounts.** Reedwing comes with no account. Lossless from Tidal needs
>   your own active subscription.
> - **YouTube, SoundCloud and Tidal don't allow apps like this one** and can block your account
>   or your connection at any time. Don't use an account you can't lose.
> - **You are responsible** for following the terms of every service and the law where you live,
>   also for the people you give an API key.
> - **Not made, approved or supported by any of these services.** Reedwing is also separate from
>   the tools it uses and the people who make them.
> - **All music belongs to its rights holders.** Support the artists you listen to.

## Start it

You need [Docker](https://docs.docker.com/get-started/get-docker/) and about 1 GB of free memory.

**1. Start Reedwing.** The first start downloads everything and takes a few minutes.

```
git clone https://github.com/maya-kernel/reedwing.git
cd reedwing
docker compose up -d
```

**2. Create your account.** Open the admin page at <http://localhost:26800> and choose
a user name and a password.

**3. Make your link.** Press **New API key**, then **Copy key**. Paste it on the page at
<http://localhost:26800/configure>, choose what you like and press **Create my link**.

**4. Paste the link into your player** where it asks for an addon.

It starts again by itself whenever Docker does.

<details>
<summary>My player asks for an address and a key</summary>

The address is `http://127.0.0.1:26800`, and the key is your API key.

Without a browser, this prints the key listed as "First key" on the admin page:

```
docker compose exec reedwing reedwing key
```

</details>

## Share it

Reedwing only answers the computer it runs on. Pick how to let other people and devices in,
then make an API key for each person and send them its setup link, which opens the page with
the key filled in.

**From anywhere, at your own domain.** Open **Outside access** on the admin page, choose one
and follow its steps:

| Way in | What it needs |
| --- | --- |
| Cloudflare Tunnel | A domain on Cloudflare. Reedwing runs the tunnel itself, and your router stays as it is |
| My own reverse proxy | Caddy or Nginx, with ports 80 and 443 forwarded on your router |

At the end, Reedwing calls itself through the internet to make sure your domain really leads
to it. Setup links then use your domain by themselves.

**In your home network only.**

1. Choose a password nobody can guess. Everyone in your network can open the sign-in page too.
2. In `compose.yml`, change `"127.0.0.1:26800:26800"` to `"26800:26800"` and run
   `docker compose up -d`.
3. On the admin page, set **Address people use** to what they can open, such as
   `http://192.168.1.20:26800`.

**The admin page from anywhere.** It only opens at home, at `localhost` or your computer's
address in your network, until you change that. Under **Outside access**, switch on **Open this
admin page from outside** and scan the QR code with an authenticator app. The page then also
opens at your domain with `/admin` behind it, and asks for your user name, your password and a
code from the app.

- Each visitor gets five tries in 15 minutes. Strangers who guess can't lock you out at home.
- It needs HTTPS, and works only at the address you checked.
- Creating the account, changing Outside access and adding cookies still only work at home.
- Lost your phone? Switch it off and on again at home for a new QR code.

Everyone picks their own sound quality, music languages and what their player gets, and can
change that later by opening their link in a browser. Switch a key off or remove it on the
admin page, and its music stops at once.

> [!WARNING]
> Never forward port 26800 itself on your router: API keys would travel unprotected. Cloudflare
> may limit a tunnel that streams a lot of audio. Many listeners also make it more likely that
> YouTube blocks your connection for a while.

## Update it

When songs stop playing, YouTube has usually changed something. Press **Update** on the
admin page to get the newest yt-dlp, yt-cipher, Lavalink and its YouTube plugin. Reedwing
plays a test song with each, and goes back to the old version if that fails. This takes a
minute or two. Meanwhile songs can take about 10 seconds to start, and one that has only just
started can stop.

It also does this by itself once a week, when nobody is listening. Then it only takes
versions that have been out for two days. You can switch this off under **Updates**.

hifi-api, for Tidal, is only updated when you press the button while signed in.

Reedwing itself gets new versions from here. Run this in its folder:

```
git pull
docker compose up -d --build
```

There are also scripts that build the newest yt-dlp into the container:
`.\scripts\update.ps1` on Windows and `./scripts/update.sh` everywhere else.

## Settings

These are on the admin page and work at once:

| Setting | Default | Meaning |
| --- | --- | --- |
| Address people use | `http://127.0.0.1:26800` | Where setup links lead while you use no domain |
| People listening at once | 5 | Someone counts until five minutes after their last song has loaded |
| Space for temporary songs | 2 GB | The songs unused for longest are deleted first |
| Weekly updates | On | Keeps the programs Reedwing uses new, as described above |
| What people can use | Everything | Switch off search, radio, downloads and more for all keys |

The sliders next to an API key switch things on or off for that key alone.

Forgot your password? This removes the account, so you can create a new one. Links and
settings stay, and the admin page only opens at home again.

```
docker compose exec reedwing rm /data/admin.json
docker compose restart reedwing
```

## Use a YouTube account

You don't need one. It helps with songs that YouTube only plays for people who are signed
in, such as those with an age check.

> [!CAUTION]
> Read this before you sign in:
>
> - **For your own personal, non-commercial listening only.** It is not made for piracy, so
>   don't use it to copy or pass on music, and only download what you are allowed to keep.
> - **You need your own YouTube account.** Reedwing comes with no account.
> - **YouTube doesn't allow apps like this one** and can block your account at any time. Don't
>   use an account you can't lose.
> - **You are responsible** for following YouTube's terms and the law where you live.
> - **Not made, approved or supported by YouTube.** Reedwing is also separate from Lavalink and
>   yt-dlp and the people who make them.
> - **All music belongs to its rights holders.** Support the artists you listen to.

Lavalink and yt-dlp each have their own sign-in, under **YouTube account** on the admin page.
One is enough, and both together cover the most songs.

- **Lavalink:** press **Sign in**, open Google's page and enter the code you see.
- **yt-dlp:** press **Add cookies** and follow the steps there. It takes a `cookies.txt`, which
  a browser extension can save for you. Choose the extension with care, because it can read
  your cookies.

Cookies stop working after a while, and the admin page tells you when to add new ones. You can
only add them at `localhost`, because they are as good as a password.

The account is only used when a song doesn't play without it. The sign-ins are kept in
Reedwing's own files on your computer, never shown again, and gone when you press
**Sign out** or **Remove**.

## Lossless from Tidal

This is optional and off until you turn it on. With your own Tidal subscription, Reedwing plays
songs in CD quality, and everything Tidal doesn't have still plays from YouTube. A music video
plays as the song in it, which can be longer or shorter. Live versions, covers and remixes are
never swapped for the original. A separate open-source project, [hifi-api](https://github.com/binimum/hifi-api),
talks to Tidal in a container of its own.

> [!CAUTION]
> Read this before you turn it on:
>
> - **For your own personal, non-commercial listening only.** Allow it only for your own API
>   keys. It is not made for piracy, so don't use it to copy, download or pass on music.
> - **You need your own active Tidal subscription.** Reedwing comes with no account and gives
>   no way around paying for one.
> - **Tidal doesn't allow apps like this one** and can block your account at any time. Don't use
>   an account you can't lose.
> - **You are responsible** for following Tidal's terms and the law where you live.
> - **Not made, approved or supported by Tidal.** Reedwing is also separate from hifi-api and
>   the people who make it.
> - **All music belongs to its rights holders.** Support the artists by keeping your subscription.

1. Create a file called `.env` next to `compose.yml`, or open the one that is there, and add
   this line:

   ```
   COMPOSE_PROFILES=tidal
   ```

2. Run `docker compose up -d`.
3. On the admin page, press **Sign in** under **Tidal account** and follow the steps there.
4. In the same place, switch on your API key.

It works for keys whose sound quality is **Best**. A song that nobody prepared starts after
about two seconds. When Tidal is slow, busy or signed out, the song plays from YouTube instead.
So do music videos, which are often cut differently from the song, and songs that are protected.
Downloads never come from Tidal.

Tidal is meant for one device at a time for each account, so another app with the same account
may stop playing.

The sign-in stays in the container's own storage and is gone when you press **Sign out**. To
turn everything off again, sign out, remove the line and run
`docker compose --profile tidal rm --stop --force tidal`.

## How it works

```mermaid
flowchart LR
  player(["Your player"]) <--> reedwing["Reedwing"]
  reedwing -- "starts a song" --> lavalink["Lavalink"]
  reedwing -- "prepares the next ones" --> ytdlp["yt-dlp"]
  lavalink --> cipher["yt-cipher"]
  reedwing -- "search, pages, charts" --> youtube(["YouTube Music<br>and YouTube"])
  lavalink --> youtube
  ytdlp --> youtube
  ytdlp --> soundcloud(["SoundCloud"])
  reedwing -. "lossless, if you turn it on" .-> hifiapi["hifi-api"]
  hifiapi -.-> tidal(["Tidal"])
```

- **Lavalink** searches YouTube Music and YouTube, and starts a song in about a second.
- **yt-dlp** gets the next songs in the queue ready in better quality, and takes over
  when Lavalink can't play a song.
- **yt-cipher** works out YouTube's signed links for Lavalink.
- **hifi-api** only runs if you want [lossless from Tidal](#lossless-from-tidal). It finds the
  same recording there, by name, artist and length. In doubt, the song plays from YouTube.
- **YouTube Music**'s own pages, read without an account, give search, pages, charts, moods,
  radio, lyrics and podcasts. Answers are kept for one to twelve hours and shared by everyone,
  so YouTube is asked as little as possible. A video gets the cover of its song. Those are
  looked up slowly, so some are only there the next time you look.
- **SoundCloud** is only asked for songs YouTube doesn't seem to have.
- [**SponsorBlock**](https://sponsor.ajay.app) knows which parts of a video aren't music. It
  gets only the start of a fingerprint of the video's id.
- [**Radio Browser**](https://www.radio-browser.info) lists live stations. Reedwing passes
  their sound on, so a station sees your server and not your listeners.

Songs are kept in temporary files, which are deleted when space runs out and each time
Reedwing starts. Songs that need an age check only play with
[a YouTube account](#use-a-youtube-account).

For each API key, Reedwing keeps its name, its choices and the day it was last used. The
key itself is only kept as a fingerprint, so a lost one can't be shown again: make a new
one.

Any player can use Reedwing. The [API](docs/API.md) is a few calls and one key, and
everything besides playing a song is optional.

## License

Reedwing's own code is under the [MIT license](LICENSE). Lavalink, its YouTube plugin,
yt-dlp, Deno, yt-cipher, hifi-api and cloudflared are separate projects with their own terms.

There is no warranty. The people who make Reedwing are not liable for how it is used.
