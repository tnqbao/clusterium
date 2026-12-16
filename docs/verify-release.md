# Verify a Clusterium release

For stable releases starting with **v1.1.5**, the [release workflow](../.github/workflows/release.yml)
attests each published file, including `SHA256SUMS`, before creating a draft.
Use a [current GitHub CLI](https://cli.github.com/manual/gh_attestation_verify)
signed in to GitHub.com. In a clean directory, set `tag` to the release you
intend to install and `commit` to its independently reviewed 40-character Git
commit (not the annotated tag object).

```sh
set -eu
repo=tnqbao/clusterium
: "${tag:?Set tag to the reviewed stable release tag}"
: "${commit:?Set commit to the reviewed release commit}"
gh release download "$tag" -R "$repo"
gh attestation verify SHA256SUMS -R "$repo" \
  --signer-workflow "$repo/.github/workflows/release.yml" \
  --source-ref "refs/tags/$tag" --source-digest "$commit" \
  --deny-self-hosted-runners
sha256sum --strict -c SHA256SUMS
```

Stop on any failure. To verify just one file, pass its name instead of
`SHA256SUMS` to `gh attestation verify` with the same flags. Install the
verified local file rather than downloading it again.

This proves which workflow attested the bytes, not that the code is safe.
The two OCI **archives** are covered; registry tags, GitHub-generated source
archives and separately built Console images are not. The workflow also
checks that public image manifests match those in the verified archives.
