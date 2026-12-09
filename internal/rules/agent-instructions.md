## Releases (PublisherMCP)

This project is released with PublisherMCP as project `{project}`.
After every commit, call the `release_policy` tool with `project: {project}` and follow it. When it
says to release, do it yourself without asking: build, write the changelog per `changelog_guide`,
and publish (`publish_prepare`, upload, `publish_commit` with `source`). Wait for the user only
where the policy says so. Change the policy only when the user asks (`set_release_policy`).
