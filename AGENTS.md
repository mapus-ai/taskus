# AGENTS.md

Rules for agents working on taskus. The service and its layout: [README](README.md).
Team rules of Mapus apply here too (`mapus-ai/mapus` `AGENTS.md`): production
only by the owner's word, questions to the owner through the coordinator,
no deletion from S3.

## Always

- **Tasks and plans live in `mapus-ai/mapus`**, label `service:taskus`; the plan
  is `todo/plans/3286-taskus.md` there. Status on the Mapus board.
- **Names in code are English words**; commit messages and PR texts here are in
  English. What a person reads on the page is Russian.
- **One branch and worktree per task:** the clone on j-NUC is
  `/opt/sites/taskus`, worktrees go to `/opt/sites/taskus/.worktrees/<n>`
  (`git worktree add -b claude/<n>-<slug> .worktrees/<n> origin/main`). Do not
  commit in the clone itself.
- **Merge path:** PR → CI green → review by QA (Sveta) with the head sha → the
  coordinator (Leonid) merges with `--match-head-commit`. Then the author
  deploys to t.
- **Secrets:** the app key and the webhook secret exist only on buddy
  (`/etc/taskus/`, root 600). Never print them, never put them into git, argv,
  logs, chats or issues. The service reads secrets from files with mode 0600.
- **Read only toward GitHub.** The app has read permissions only; the team
  token (`gh` of agents, with write access) is never used by the service or on
  the server.
- **Tests never touch the network.** GitHub answers are fixtures in
  `testdata/`.
- **Stands:** only `taskus-t` until the owner gives the word on production.
  Restart only your own containers (`taskus-t`); never touch Mapus, Datus,
  nginx or host roles on buddy by hand — nginx goes through a PR to the
  Mapus role.

## Frontend

- Svelte 5 with runes, TypeScript strict. No inline scripts or styles: the
  CSP is `default-src 'self'` plus the Yandex Metrika mirrors in
  `script-src`, `img-src`, `connect-src`, `frame-src` (`internal/server/server.go`, mapus#3350;
  the counter loads from a module, `web/src/lib/metrika.ts`). Dynamic styles go through `style:` directives
  (CSSOM), never a `style` attribute string.
- Text from GitHub (titles) is rendered as text, never as HTML.
- Fonts are files, no CDN: Onest comes with the shared style sheet of mapus (`static/fonts/site/` there, OFL; README, «Shared style sheet»).
