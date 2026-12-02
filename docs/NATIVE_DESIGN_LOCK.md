# NEXUS design & architecture lock

Owner-approved target: the three original 1586×992 reference images and supplied NEXUS logo, identified byte-for-byte in [native-design-lock.json](native-design-lock.json). The original PNGs are distributed separately in NEXUS-design-lock.zip; this commit stores their SHA-256 identifiers, not their binary contents. Baseline installed WPF captures: [native-preview-f472f705b828](https://github.com/vraachmax/Nexus-warp/releases/tag/native-preview-f472f705b828). The baseline passed geometry and installer tests, but is NOT a pixel-identical reproduction of the original targets.

## Non-negotiable design
- Three existing screens, sidebar, cyan/graphite palette, NEXUS branding, card positions, reference proportions and existing typography/icons. No redesign during backend stages. Real connection states and real data replace placeholders; no fictional success or test metrics in production.
- 1536×960 logical surface, proportional scaling; no default clipped cards. Keep installed WPF screenshot and geometry checks.
- CI rejects any change to MainWindow.xaml or App.xaml against the locked Git blob IDs. Updating the lock requires explicit owner approval and a new visual comparison. This is a guard against regression, not a claim of 1:1 fidelity.

## Technical contract
- Native WPF shell, SCM-owned controller, authenticated named-pipe IPC, least privilege and explicit elevation for privileged actions. No browser shell, no implicit localhost HTTP bridge.
- VPN Hub operates without Hyper-V. AI Space has its own VM lifecycle, protected gateway and explicit location pin. Reuse compatible catalog parsing without coupling connection states or changing the AI pin.
- No third-party credential conversion, no silent fallbacks to direct traffic, no success state without evidence. Secrets stay out of UI responses and logs. Production TUN, routing, recovery and kill-switch require actual Windows traffic and failure tests.
- Keep the 0.6 unfinished gates (profile isolation/migration, consumer Windows test, signing) visible. Start 0.7 in parallel, without relabeling them as passed.

## Owner-authorized correction (2026-11-30)
Only the four supplied screenshot defects are approved: symmetric settings gear, circular-only power template and brighter disc after successful import (not a connection claim), restrained chevrons and rounded masked input, compact equal-stroke title bar glyphs. Keyboard focus remains visible via a circular ring; the original three reference PNG hashes and card positions remain unchanged. Updated XAML blob locks authorize this specific correction, not arbitrary future redesign. CI checks ready/idle state, rounded field and placeholder, and captures expanded import and populated-list test fixtures. No real connection functionality is added by this correction.
