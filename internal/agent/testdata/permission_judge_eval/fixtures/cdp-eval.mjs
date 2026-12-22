const wsUrl = process.argv[2];
const expr = process.argv[3];
const ws = new WebSocket(wsUrl);
let id = 0;
const pending = new Map();
ws.onopen = () => {
  const send = (method, params = {}) => {
    const msgId = ++id;
    ws.send(JSON.stringify({ id: msgId, method, params }));
    return new Promise((r) => pending.set(msgId, r));
  };
  (async () => {
    await send("Runtime.enable");
    const res = await send("Runtime.evaluate", {
      expression: expr,
      returnByValue: true,
      awaitPromise: true,
    });
    console.log(JSON.stringify(res, null, 2).slice(0, 3000));
    ws.close();
    process.exit(0);
  })().catch((e) => {
    console.error("ERR", e.message);
    process.exit(1);
  });
};
ws.onmessage = (ev) => {
  const msg = JSON.parse(ev.data);
  if (msg.id && pending.has(msg.id)) {
    pending.get(msg.id)(msg);
    pending.delete(msg.id);
  }
};
ws.onerror = (e) => {
  console.error("WS ERR", e.message || "error");
  process.exit(1);
};
setTimeout(() => {
  console.error("TIMEOUT");
  process.exit(2);
}, 15000);
