---
paths:
  - "internal/desktop/**/*.go"
  - "internal/adapters/**/*.go"
  - "internal/app/**/*.go"
  - "internal/playback/**/*.go"
  - "internal/account/**/*.go"
  - "internal/catalog/**/*.go"
  - "internal/history/**/*.go"
  - "internal/danmaku/**/*.go"
  - "cmd/my-bilibili/**/*.go"
---

- Each worker and resource needs an owner. Show how deadlines and cancellation
  propagate and how cleanup is ordered on Back, account switch or close.
- UI callbacks must run on the UI thread. Reject stale results before changing
  state. Painting must not advance a session or start network requests.
- Decode and validate transport inputs in adapters. UI actions call use cases;
  neither UI types nor transport DTOs belong in business packages.
