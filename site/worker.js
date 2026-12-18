importScripts('wasm_exec.js');

const go = new Go();

WebAssembly.instantiateStreaming(fetch('gopdf.wasm'), go.importObject).then(
  ({ instance }) => {
    go.run(instance);
    postMessage({ version: gopdf.version });
  },
  (error) => postMessage({ error: String(error) }),
);

onmessage = ({ data: { name, arg }, ports: [reply] }) => {
  const started = performance.now();

  try {
    reply.postMessage({ ...gopdf[name](arg), ms: performance.now() - started });
  } catch (error) {
    reply.postMessage({ error: String(error), crashed: true });
  }
};
