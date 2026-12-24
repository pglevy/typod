# Typod

A simple, beautiful podcast player for your personal podcast collection. A small Go server fetches your feeds and serves the player. It's set up to run on [Vercel](https://vercel.com).

## ✨ Features

- **📱 Mobile-first design** - Clean, responsive interface optimized for phones
- **🎧 Automatic updates** - Fetches your podcast feeds daily and updates the playlist
- **💾 Remembers your spot** - Pick up right where you left off, even after closing your browser
- **⚡ Fast & lightweight** - One small server, no database, optimized images (WebP format)
- **🌓 Light/dark mode** - Automatically matches your system theme preference
- **🔒 Privacy-focused** - All playback data stays in your browser, nothing tracked

## 🚀 Use This Template

Want your own podcast player? Here's how to set it up (no coding required):

### 1. Create Your Repository

1. Click the green **"Use this template"** button at the top of this page
2. Name your repository (e.g., `my-podcasts`)

### 2. Create Your Feed List

1. Go to [gist.github.com](https://gist.github.com) and create a new Gist
2. Add your podcast RSS feed URLs, **one per line**:
   ```
   https://feeds.example.com/podcast1.xml
   https://feeds.example.com/podcast2.xml
   ```
3. Save the Gist (can be public or secret)
4. Copy the Gist ID from the URL (e.g., `https://gist.github.com/YOUR-USERNAME/GIST-ID`) and form the raw URL like this:
   ```
   https://gist.githubusercontent.com/YOUR-USERNAME/GIST-ID/raw/feeds.txt
   ```
   Using this format (without a commit hash) ensures the server always fetches the latest version of your feed list.

### 3. Deploy to Vercel

1. In Vercel, [import your repository](https://vercel.com/new) as a new project. The build settings come from [`vercel.json`](vercel.json).
2. Add an environment variable named `FEED_GIST_URL`, with your raw Gist URL from step 2 as its value
3. Click **Deploy**

🎉 That's it! Your player will update every day at 5 PM ET, and Vercel will redeploy it when you push changes.

## ⚙️ Customization

### Change the Update Time

New episodes are fetched the first time someone opens the player after **5:00 PM ET**. To change this, edit `refreshHour` and `eastern` in [`internal/library/library.go`](internal/library/library.go).

### Update Your Feed List

Just edit your Gist and add/remove feed URLs. The next daily update will pick up the changes. To see them sooner, redeploy the project in Vercel.

---

## 👨‍💻 Development

Want to customize the code? Here's how to run it locally:

### Prerequisites

- [Go](https://go.dev/dl/) 1.27 or later
- [Node.js](https://nodejs.org/) 24 or later

### Development Server

Run the Go server, which provides the podcast data:

```bash
FEED_GIST_URL=<your-gist-url> go run .
```

In another terminal, run the Vite server, which reloads the page as you edit it:

```bash
npm install
npm run dev
```

Then open `http://localhost:5173`.

### Testing

```bash
go test ./...
npm test
npm run typecheck
```

### Build for Production

```bash
npm run build
go build
```

This makes a single file, `typod`, with the frontend inside it. Run it with `FEED_GIST_URL` set, and `PORT` if you don't want port 3000.

## 📐 Architecture

- **Server** (`main.go`, `internal/`): Go. Fetches the RSS feeds, merges the episodes into a single sorted list, and converts artwork to small WebP images.
- **Updates**: There is no scheduled job. The data expires at 5 PM ET, and the next request fetches the feeds again. If a feed can't be fetched, the server keeps its last good copy while it's running and tries again after 15 minutes.
- **Storage**: None. Data is kept in memory and in the cache of Vercel's CDN.
- **Frontend** (`src/`): Vanilla TypeScript, built with Vite. Renders the episode list, plays audio via HTML5 `<audio>`, and saves your place to localStorage.
- **Styling**: Mobile-first CSS with warm color palette, Source Serif 4 headings

## 📄 License

MIT - feel free to use this for your own podcast player!
