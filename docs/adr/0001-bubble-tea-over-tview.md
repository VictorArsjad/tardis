# Bubble Tea v2 instead of tview, even though k9s uses tview

tardis copies k9s's UX but not its TUI library. tardis has to run inside minimal Kubernetes pods over `kubectl exec`, where `TERM` is often unset or `dumb`. Bubble Tea v2 writes plain ANSI codes, needs no terminfo, turns colour off cleanly, and does nothing while idle. tview depends on tcell's terminal detection, has no tagged releases, and k9s itself runs a fork of it.

## Considered Options

- **tview + tcell**: ready-made modals, forms and tables, so a k9s look takes less code. Rejected because nobody has confirmed it starts with `TERM` unset, and pinning an untagged commit is a risk.
- **gocui**: low activity, and we would have to write the widgets ourselves.

## Consequences

Modals and dialogs are built by hand with lipgloss v2 layers. A spike build must confirm binary size, idle memory, and startup with `TERM` unset before any feature work. If the spike fails, revisit this decision.
