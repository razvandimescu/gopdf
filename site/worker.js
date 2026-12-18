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
    const result = gopdf[name](arg);
    if (!result) {
      throw new Error('gopdf stopped');
    }
    reply.postMessage({ ...result, ms: performance.now() - started });
  } catch (error) {
    reply.postMessage({ error: error.message, crashed: true });
  }
};
