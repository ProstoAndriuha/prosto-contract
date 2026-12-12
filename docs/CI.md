# Compare a contract in GitLab CI or Bitbucket Pipelines

Run `prosto-contract check` with two file paths: the contract at the PR's
merge base and the same contract in the checked-out revision. The examples
assume both revisions contain `contracts/user.schema.json`; adjust that path
for your repository. Keep a recognized extension on the temporary file so
the CLI can select the correct adapter.

The gate fails when the CLI detects a breaking change. A missing base commit
or contract is also an error, not a compatibility pass.

## GitLab CI

Add this job to `.gitlab-ci.yml`. It runs only for merge request pipelines and
uses GitLab's [merge request diff base SHA](https://docs.gitlab.com/ci/variables/predefined_variables/).
Set clone depth to zero so older commits are available.

```yaml
prosto-contract:
  image: golang:1.27.4
  variables:
    GIT_DEPTH: "0"
  rules:
    - if: '$CI_PIPELINE_SOURCE == "merge_request_event"'
  script:
    - |
      set -eu
      go install github.com/ProstoAndriuha/prosto-contract/cmd/prosto-contract@v0.1.1
      contract=contracts/user.schema.json
      old=$(mktemp -d)
      trap 'rm -rf "$old"' EXIT
      git show "${CI_MERGE_REQUEST_DIFF_BASE_SHA:?}:$contract" > "$old/user.schema.json"
      "$(go env GOPATH)/bin/prosto-contract" check "$old/user.schema.json" "$contract"
```

## Bitbucket Pipelines

Add a pull request step to `bitbucket-pipelines.yml`. Use the
[destination branch variable](https://support.atlassian.com/bitbucket-cloud/docs/variables-and-secrets/)
to fetch the correct target branch. The [pull request pipeline](https://support.atlassian.com/bitbucket-cloud/docs/pipeline-start-conditions/)
builds the source with the destination merged in, so compare the destination
with the checked-out candidate rather than treating HEAD as the unmerged
source commit.

```yaml
image: golang:1.27.4
clone:
  depth: full
pipelines:
  pull-requests:
    "**":
      - step:
          name: Check contract compatibility
          script:
            - |
              set -eu
              go install github.com/ProstoAndriuha/prosto-contract/cmd/prosto-contract@v0.1.1
              target=${BITBUCKET_PR_DESTINATION_BRANCH:?}
              git fetch origin "+refs/heads/$target:refs/remotes/origin/$target"
              contract=contracts/user.schema.json
              old=$(mktemp -d)
              trap 'rm -rf "$old"' EXIT
              base=$(git merge-base HEAD "refs/remotes/origin/$target")
              git show "$base:$contract" > "$old/user.schema.json"
              "$(go env GOPATH)/bin/prosto-contract" check "$old/user.schema.json" "$contract"
```

For GitHub Actions, use the [official composite action recipe](../integrations/github-action/README.md).
