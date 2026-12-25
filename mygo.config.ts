import { defineConfig } from "mygo-cli";

export default defineConfig({
  name: "skate",
  identifier: "app.skate.desktop",
  version: "0.1.1",
  // `mygo dev` runs devCommand and loads devUrl; `mygo build` runs
  // buildCommand and embeds frontendDist into the app.
  devUrl: "http://localhost:5173",
  devCommand: "bun run dev:web",
  buildCommand: "bun run build:web",
  frontendDist: "dist",
  bindings: "src/mygo.ts",
  out: "build",
  // Signed updates from the repository's GitHub releases: `mygo build` writes
  // update-<target>.json and a signed archive per platform when the private
  // key is set (MYGO_UPDATER_PRIVATE_KEY in CI, or updates.privateKey). The
  // app checks releases/latest at launch and installs the signed archive
  // itself. docs/07-release.md covers the key and the release flow.
  updates: {
    publicKey: "48MaUbxnfhRXtKNygmHrI4Crgrj1atl+biHKDVZySJc=",
    github: "qy527145/skate",
  },
  // Phones: `mygo dev -platform ios` and `-platform android` run the app on a
  // simulator, an emulator or a device (`mygo devices` lists them, and
  // `mygo doctor` tells what is missing). What devices and stores need:
  // ios: { team: "ABCDE12345", infoPlist: { NSCameraUsageDescription: "Scan receipts." } },
  // android: { keystore: "upload.jks", keyAlias: "upload", permissions: ["CAMERA"] },
});
