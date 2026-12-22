---
name: verify-ui
description: Use after changing anything under web/ (pages, components, styles, ES modules) or an API response the frontend reads, when asked to check, screenshot or try the Craftkeeper UI, or when the UI looks broken, blank, misaligned or wrong on a phone.
---

# Verify the UI in a real browser

`make check` never executes the JavaScript. This skill runs the real binary in a headless browser,
isolated from production: temporary data, a free port, and a fake Docker socket with three
invented servers (vanilla stopped, Fabric running, Pumpkin stopped). Never point a browser test at port 8090.

## Run

```bash
make check LOG=.cache/claude-check.log     # the UI is embedded: an old binary shows the old UI
node .claude/skills/verify-ui/scripts/verify-ui.mjs --out <scratchpad>/ui
```

It goes through setup, login, every page and every server tab, at desktop and phone width, in
about 20 seconds. `--only server-stopped-resources` limits it to matching screens while you iterate.

| Exit | Meaning |
|---|---|
| 0 | Nothing detected automatically |
| 1 | `PROBLEM` lines: uncaught errors, console and CSP errors, failed requests, external requests, page wider than the screen, errors in the panel log |
| 2 | Could not run; the message says why |

## Look at the screenshots

Exit 0 does not mean the screen is right. Open the images of every screen you changed, desktop
**and** mobile, and check: the new element is there and readable, nothing overlaps or is cut,
labels are correct, empty and disabled states make sense.

## Exercise the change

The tour opens screens; it does not click your feature. Write a steps file in the scratchpad and
pass it with `--steps` (add `--only none` to skip the tour):

```js
export default async ({ page, goto, tab, shot, check, servers }) => {
  await goto(`servers/${servers.stopped.id}`);
  await page.getByRole('button', { name: 'Start', exact: true }).click();
  await page.getByText('Running', { exact: true }).waitFor();
  check(await page.getByRole('button', { name: 'Stop', exact: true }).isVisible(), 'Stop is offered once running');
  await shot('after-start');
};
```

`page` is a Playwright page. Cover the success path and one refusal (invalid input, or an action
not allowed while running). An expected 4xx is reported as a `PROBLEM`: name it as expected.

## What this does not prove

Container creation, version changes, console replies, players online and backups of a running
server need real Docker or a real game: the fake answers 501, stays silent, or lets them fail.
Leave those under "Não verificado ao vivo" in `MEMORY.md`, with steps for the user. The Mods and
World tabs fetch their catalogs from the internet, so a 503 there may be the source being down.

## Report

Say which screens you looked at, what you exercised, each problem with its screenshot path, and
what is left for the user. Report problems that existed before your change separately.
