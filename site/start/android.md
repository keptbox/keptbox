# The Android app

<Shot phone name="phone-home" alt="The app's Home: free space, the latest photos and files" />

## Install it

The app needs Android 7.0 or newer.

<p class="buttons">
<a class="kb-button big brand" href="https://github.com/keptbox/keptbox/releases/latest/download/KeptBox.apk">Download for Android</a>
</p>

Open the file on your phone. Android asks once to allow installing from your browser: allow it. On a computer, [scan the code](/download) with your phone.

[Obtainium](https://github.com/ImranR98/Obtainium) can install it as well and keep it up to date. The app also
says itself when a new version is out.

## Sign in

Enter your server's address, your username and your password. The address is the one you open in a browser, with
`https://` if you have it. If the address is not encrypted, the app warns you: fine at home, not outside.

## At home and away

At home the phone can reach the server directly, which is much faster. At the top of *Settings* you can give both
addresses: the one at home, such as `http://192.168.1.20:8080`, and the one from outside. With *Automatic* the app
uses the home address when it can. Before it does, the server there has to prove that it is yours, so the app does
not sign in to a stranger's machine on another network.

If your server is only in [Tailscale](https://tailscale.com), switch on **Turn on Tailscale when needed** on the same page. When you open
KeptBox and the server does not answer, the app asks Tailscale to connect, and goes on by itself as soon as it has. It never turns Tailscale
off. This needs the Tailscale app on your phone.

## More in the app

- **On this phone** (*Settings*): files kept on the phone, to open without a connection.
- **Lock the app** (*Settings → Security*): ask for your fingerprint or screen lock when it opens.
- **Start page** (*Settings → Appearance*): what the app opens with. Home, My files, all photos and videos, only photos, only videos, albums
  or music. A dot on Home in the bar says that something waits there.
- **Style** and **Home** (*Settings → Appearance*): how it looks, with icons for your files to choose from (letters or symbols), and what the Home page shows.
- **Logs** (*Settings*): what the app did, if a backup or upload does not go as it should.
