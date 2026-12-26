# Radarr IMDb Lists

Gets public IMDb watchlists, lists and charts into Radarr again.

Radarr's built-in IMDb lists stopped working around 10 December 2026, with "All lists are unavailable due to failures" ([Radarr issue 12262](https://github.com/Radarr/Radarr/issues/12262)). This small container reads the list from IMDb and gives it to Radarr as a custom list. It needs no account, key or settings, and uses about 4 MB of memory.

## Run it

Add it to the Compose file Radarr is in:

```yaml
services:
  radarr-imdb-lists:
    image: ghcr.io/shakogegia/radarr-imdb-lists:latest
    container_name: radarr-imdb-lists
    restart: unless-stopped
```

If Radarr isn't in the same Docker network, publish the port with `ports: ["8000:8000"]` and use your server's address below. There is no login, so keep it off the internet.

## Add a list to Radarr

1. Take the list's address on IMDb and replace `https://www.imdb.com` with `http://radarr-imdb-lists:8000`.
2. In Radarr, go to **Settings → Lists → + → StevenLu Custom** and paste it as the URL.
3. Press **Test**, then **Save**.

| IMDb list | Address for Radarr |
|---|---|
| Watchlist | `http://radarr-imdb-lists:8000/user/ur12345678/watchlist` |
| Watchlist, new kind of address | `http://radarr-imdb-lists:8000/user/p.abc123/watchlist` |
| Any list | `http://radarr-imdb-lists:8000/list/ls055592025` |
| Top 250 | `http://radarr-imdb-lists:8000/chart/top` |
| Most popular | `http://radarr-imdb-lists:8000/chart/moviemeter` |
| Lowest rated | `http://radarr-imdb-lists:8000/chart/bottom` |
| Top rated English | `http://radarr-imdb-lists:8000/chart/top-english-movies` |

The watchlist or list must be public on IMDb. If **Enable Automatic Add** is on, Radarr adds every film on it that you don't have yet, so check the list first.

## Good to know

- **Films only.** Series, episodes and games are left out.
- **All or nothing.** If IMDb fails partway through, Radarr gets an error instead of a short list, so it never takes missing films for removed ones.
- **When it fails,** `docker logs radarr-imdb-lists` says why.
- **It can break.** It asks IMDb the way IMDb's own website does, which isn't an official API. IMDb can change it at any time.
- **IMDb's terms apply to you.** IMDb allows only limited, non-commercial use of its data. Use this for your own Radarr, and don't offer it as a public service.

## Build it yourself

```sh
docker build -t radarr-imdb-lists .
```

The build runs the tests. It is one Go program with no dependencies.

Not affiliated with IMDb or Radarr. [MIT licence](LICENSE).
