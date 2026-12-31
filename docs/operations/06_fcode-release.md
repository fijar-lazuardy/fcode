# fcode releases

`.github/workflows/release.yml` builds what the install script and the website download.

1. Tag the commit and push the tag: `git tag v1.2.3 && git push origin v1.2.3`. A suffix such as `v1.2.3-rc.1` marks a prerelease, which `releases/latest` skips.
2. Wait for the workflow. It builds the server for Linux x64 and ARM64 and the desktop packages, checks `install.sh` against them, and creates a **draft** release. The version comes from the tag; no file needs editing.
3. Check the draft: both server archives, the desktop packages for both architectures, the macOS `.zip`, `install.sh` and `SHA256SUMS`.
4. Publish it. Nothing is downloadable before this.

Running the workflow by hand builds everything as workflow artifacts without creating a release.

If the publish job fails after creating the draft, delete the draft before rerunning it.

The download links carry no version, so renaming an asset breaks the website and earlier copies of `install.sh`. The macOS app is not notarized.
