// MyGo 0.10 evaluates this default-exported object with Bun or Node >=22.6.
// No generated mygo.json, frontend build command, or npm dependencies are needed.
const version = process.env.AGENTLENS_VERSION || "0.1.0-dev";
const publicKey = process.env.MYGO_UPDATER_PUBLIC_KEY?.trim();
const privateKey = process.env.MYGO_UPDATER_PRIVATE_KEY?.trim();
const notaryProfile = process.env.AGENTLENS_NOTARY_PROFILE;
const notaryKeychain = process.env.AGENTLENS_NOTARY_KEYCHAIN;
const signingIdentity = process.env.AGENTLENS_SIGNING_IDENTITY || "-";

if (Boolean(publicKey) !== Boolean(privateKey)) {
  throw new Error("Set both MYGO_UPDATER_PUBLIC_KEY and MYGO_UPDATER_PRIVATE_KEY, or neither");
}
if (notaryKeychain && !notaryProfile) {
  throw new Error("AGENTLENS_NOTARY_KEYCHAIN requires AGENTLENS_NOTARY_PROFILE");
}
if (notaryProfile && !signingIdentity.startsWith("Developer ID Application:")) {
  throw new Error("Notarization requires AGENTLENS_SIGNING_IDENTITY to be a Developer ID Application identity");
}

export default {
  name: "AgentLens",
  slug: "agentlens",
  identifier: "io.github.amlun.agentlens",
  version,
  copyright: "© 2026 Amlun",
  main: "./cmd/agentlens",
  icon: "assets/brand/agentlens-icon.png",
  out: ".work/native",
  macos: {
    minimumSystemVersion: "13.0",
    signingIdentity,
    ...(notaryProfile
      ? { notarize: { keychainProfile: notaryProfile, ...(notaryKeychain ? { keychain: notaryKeychain } : {}) } }
      : {}),
  },
  linux: {
    webview: false,
    formats: [],
  },
  ...(publicKey
    ? { updates: { publicKey, github: "amlun/agentlens", tagPrefix: "v", deltas: 0 } }
    : {}),
};
