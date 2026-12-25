// What the window says of a provider and of what the user signed in with. Pure,
// as parts.js.

// providerName is the name to show. Without one, the id: the server does the same
// for a provider it does not know.
export function providerName(state) { return state.providerName || state.provider || ""; }

const own = (table, id, other = "") => Object.hasOwn(table, id) ? table[id] : other;

// The help of each provider, by its id: where to find what it gives, only as its
// own site says it. "" for a provider without one.
const TOKEN_HELP = { nordvpn: "Where to find it: Nord Account › NordVPN › Set up NordVPN manually › Access token." };
const KEY_HELP = {
  surfshark: "Where to create it: your Surfshark account › VPN › Manual setup › Desktop or mobile › WireGuard › I don't have a key pair. " +
    "Surfshark shows it only once. Paste the private key, not the public one."
};
const USERNAME_HELP = {
  pia: "It looks like p1234567, not your email address. Where to find it: the welcome email from Private Internet Access.",
  expressvpn: "Not the ones of your ExpressVPN account. They are on the same page as the file.",
  cyberghost: "Enter the username and password that CyberGhost gives for this file.",
  openvpn: "Only if your VPN provider gave you a username and password for this file."
};
export function usernameHelp(id) { return own(USERNAME_HELP, id); }

// A file of any provider has a help.
const FILE_HELP = {
  protonvpn: "Where to create it: account.protonvpn.com › Downloads › WireGuard configuration. It stays on your NAS.",
  ipvanish: "IPVanish gives you this file. It stays on your NAS.",
  expressvpn: "Where to find it: the setup page of ExpressVPN › Advanced setup › Manual configuration. Each file is for one location. It stays on your NAS.",
  cyberghost: "CyberGhost gives you this file. If the download is a ZIP file, extract it first, then add all its files together. They stay on your NAS.",
  openvpn: "Your VPN provider gives you this file. If other files came with it, add them all together. They stay on your NAS."
};
export function fileHelp(id) { return own(FILE_HELP, id, "Your VPN provider gives you this file. It stays on your NAS."); }

// FILES are the kinds of sign-in with a file. word: what it is called. large:
// when it has more than max bytes, as in Go. body: how it is sent. others: how
// many files may come with it, the certificates and keys that it names.
export const FILES = {
  file: { word: "WireGuard file", type: ".conf", accept: ".conf,text/plain", others: 0, empty: "Choose a WireGuard file.",
    max: 32 << 10, large: "This file is too large for a WireGuard file. Choose another one.", body: (conf, confName) => ({ conf, confName }) },
  file_login: { word: "OpenVPN file", type: ".ovpn", accept: ".ovpn,.crt,.cer,.pem,.key", others: 4, empty: "Choose an OpenVPN file.",
    max: 64 << 10, large: "This file is too large for an OpenVPN file. Choose another one.", body: (file, fileName, extra) => ({ file, fileName, ...extra.length && { extra } }) }
};

// SECRETS are the kinds of sign-in with one secret field, by the name of the
// field in the request, which is the kind itself.
export const SECRETS = {
  token: { label: "Access token", again: "New access token", empty: "Paste your access token.", help: (id) => own(TOKEN_HELP, id) },
  key: { label: "Private key", again: "New private key", empty: "Paste your private key.", help: (id) => own(KEY_HELP, id) }
};

// readSecret is what to send, or what is missing.
export function readSecret(kind, typed) {
  const value = typed.trim();
  return value ? { body: { [kind]: value } } : { error: SECRETS[kind].empty };
}

// FILE_ERRORS are the codes about the file itself: only another file helps.
export const FILE_ERRORS = ["invalid_file", "file_too_large", "file_no_endpoint", "file_many_peers"];

// badSecret: the error is about what the user signed in with, or typed.
export function badSecret(code) { return code === "bad_credentials" || code === "invalid_key"; }

// The words that depend on what the user signed in with (account.sign). A file
// alone has its own, see isFile.
const SIGN_WORDS = {
  token: {
    saved: ({ tokenEnd }) => tokenEnd ? "Token ending in " + tokenEnd : "Token saved",
    update: "Update token", deleted: "Your token is deleted from the NAS",
    kept: "Your current token is still in use.", checking: "Checking the new token"
  },
  key: {
    // Never "accepted" nor "revoked": the provider is not asked about a key.
    saved: () => "Signed in with a private key",
    update: "Update key", deleted: "Your private key is deleted from the NAS",
    kept: "Your current key is still in use.", checking: "Checking the new key"
  },
  login: {
    // 0.5.0 drops both when it saves the settings: none after going back to it.
    saved: ({ username }) => username ? "Signed in as " + username : "Username and password missing",
    update: "Update password", deleted: "Your username and password are deleted from the NAS",
    kept: "Your current password is still in use.", checking: "Checking your username and password"
  },
  file_login: {
    // Never "Signed in as": nothing is asked to the provider when it is saved.
    // A file of the "OpenVPN file" choice may need none.
    saved: ({ username }, brand) => username ? "Username: " + username : brand ? "Username and password missing" : "",
    update: "Update password", deleted: "Your file, username and password are deleted from the NAS",
    kept: "Your current password is still in use.", checking: "Checking your username and password"
  }
};

// signKind is guessed for a state of 0.5.0, which has no account.sign.
export function signKind(state) { return state.account?.sign || (state.provider === "wireguard" ? "file" : "token"); }

// isFile: a WireGuard or an OpenVPN file, whatever the provider. isBrand: the
// file of a provider that has a name, not of the choices of a file.
export function isFile(state) { return Object.hasOwn(FILES, signKind(state)); }
export function isBrand(state) { return isFile(state) && !isPlainFile(state.provider); }
export function isPlainFile(id) { return id === "wireguard" || id === "openvpn"; }

// hasLogin: signed in with a username and a password, with a file or not.
export function hasLogin(state) { return ["login", "file_login"].includes(signKind(state)); }

// fileWord is "WireGuard file" or "OpenVPN file", for a state that isFile.
export function fileWord(state) { return FILES[signKind(state)].word; }

// protocol is a name to show. A server before OpenVPN does not send it.
export function protocol(state) { return state.status.protocol || "WireGuard"; }

// signWords is undefined for a file alone, and for a kind that this window has
// no form for: nothing can be updated then.
export function signWords(state) {
  const kind = signKind(state);
  return Object.hasOwn(SIGN_WORDS, kind) ? SIGN_WORDS[kind] : undefined;
}
