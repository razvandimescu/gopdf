const READ_LIMIT_MS = 20_000;
const SAMPLE = 'sample-statement.pdf';

const at = (id) => document.getElementById(id);

const make = (name, attributes = {}, ...children) => {
  const element = document.createElement(name);
  Object.assign(element, attributes);
  element.append(...children);
  return element;
};

const draw = (name, attributes, text = '') => {
  const element = document.createElementNS('http://www.w3.org/2000/svg', name);
  Object.entries(attributes).forEach(([key, value]) => element.setAttribute(key, value));
  element.textContent = text;
  return element;
};

const reportUrl = (version) =>
  `https://github.com/razvandimescu/gopdf/issues/new?${new URLSearchParams({
    title: 'Wrong or missing table',
    body: `gopdf ${version}, demo page\n\nWhat is wrong:\n\nDoes the table have drawn lines:\n\nPlease don’t attach a private file.`,
  })}`;

let reader;
let dropBusyReader = () => {};
let held;

const startReader = () =>
  new Promise((resolve, reject) => {
    const worker = new Worker('worker.js');
    worker.onmessage = ({ data }) => {
      if (data.error) {
        reject(new Error(data.error));
        return;
      }
      at('version').textContent = data.version;
      at('report').href = reportUrl(data.version);
      resolve(worker);
    };
    worker.onerror = () => reject(new Error('the worker did not start'));
  }).catch((error) => {
    reader = held = undefined;
    throw error;
  });

const ready = () => (reader ??= startReader());

const call = async (name, arg) => {
  const mine = ready();
  const worker = await mine;

  return new Promise((resolve, reject) => {
    const { port1, port2 } = new MessageChannel();
    const replaceReader = () => {
      worker.terminate();
      if (reader === mine) {
        reader = held = undefined;
      }
    };
    const timer = setTimeout(() => {
      replaceReader();
      reject(new Error(`it took longer than ${READ_LIMIT_MS / 1000} seconds`));
    }, READ_LIMIT_MS);
    dropBusyReader = replaceReader;

    port1.onmessage = ({ data }) => {
      clearTimeout(timer);
      if (dropBusyReader === replaceReader) {
        dropBusyReader = () => {};
      }
      port1.close();
      if (data.crashed) {
        replaceReader();
      }
      if (data.error) {
        reject(new Error(data.error));
      } else {
        resolve(data);
      }
    };
    worker.postMessage({ name, arg }, [port2]);
  });
};

const say = (text, failed = false) => {
  at('status').textContent = text;
  at('status').classList.toggle('failed', failed);
};

const countOf = (count, noun) => `${count} ${noun}${count === 1 ? '' : 's'}`;

const boxOf = ({ x, y, width, size }) => ({ left: x, right: x + Math.max(width, 1), top: y - size * 0.8, bottom: y + size * 0.25 });

const around = (boxes) => ({
  left: Math.min(...boxes.map((box) => box.left)),
  right: Math.max(...boxes.map((box) => box.right)),
  top: Math.min(...boxes.map((box) => box.top)),
  bottom: Math.max(...boxes.map((box) => box.bottom)),
});

const boxesOf = (cells) => cells.flatMap((cell) => cell?.spans ?? []).map(boxOf);

const between = (groups, end, start) =>
  groups.slice(1).flatMap((group, i) => {
    const [from, to] = [groups[i][end], group[start]];
    return from <= to ? [(from + to) / 2] : [];
  });

const markTable = ({ columns, rows }) => {
  const boxes = boxesOf(rows.flat());
  if (!boxes.length) {
    return [];
  }

  const edge = around(boxes);
  const [left, right, top, bottom] = [edge.left - 5, edge.right + 5, edge.top - 4, edge.bottom + 4];
  const filled = (groups) => groups.map(boxesOf).filter((group) => group.length).map(around);
  const across = between(filled(rows), 'bottom', 'top');
  const down = between(filled(columns.map((_, i) => rows.map((row) => row[i]))), 'right', 'left');

  return [
    `M${left} ${top}H${right}V${bottom}H${left}Z`,
    ...down.map((x) => `M${x} ${top}V${bottom}`),
    ...across.map((y) => `M${left} ${y}H${right}`),
  ].map((d, i) => {
    const line = draw('path', { d, class: 'mark', pathLength: 1 });
    line.style.animationDelay = `${Math.min(i * 45, 900)}ms`;
    return line;
  });
};

const link = (cell, boxes) => {
  const light = (on) => [cell, ...boxes].forEach((element) => element.classList.toggle('lit', on));
  [cell, ...boxes].forEach((element) => {
    element.addEventListener('pointerenter', () => light(true));
    element.addEventListener('pointerleave', () => light(cell === document.activeElement));
  });
  cell.addEventListener('focus', () => light(true));
  cell.addEventListener('blur', () => light(false));
  boxes.forEach((box) => box.addEventListener('click', () => cell.focus()));
};

const STEPS = { ArrowUp: [-1, 0], ArrowDown: [1, 0], ArrowLeft: [0, -1], ArrowRight: [0, 1] };

const moveFocus = (event) => {
  const step = STEPS[event.key];
  if (!step || event.altKey || event.ctrlKey || event.metaKey) {
    return;
  }
  event.preventDefault();
  const row = event.target.parentElement;
  row.parentElement.rows[row.sectionRowIndex + step[0]]?.cells[event.target.cellIndex + step[1]]?.focus();
};

const keepOneTabStop = ({ target, currentTarget }) => {
  currentTarget.querySelector('[tabindex="0"]').tabIndex = -1;
  target.tabIndex = 0;
};

const csvOf = ({ columns, rows }) =>
  [columns, ...rows.map((row) => row.map((cell) => cell?.text ?? ''))]
    .map((row) => row.map((text) => (/[",\r\n]/.test(text) ? `"${text.replaceAll('"', '""')}"` : text)).join(','))
    .join('\r\n');

const jsonOf = ({ columns, rows }) =>
  JSON.stringify({ columns, rows: rows.map((row) => row.map((cell) => cell?.text ?? '')) }, null, 2);

const copyButton = (format, textOf) => {
  const label = `Copy ${format}`;
  const button = make('button', { type: 'button', textContent: label, ariaLive: 'polite' });
  button.addEventListener('click', async () => {
    button.textContent = await navigator.clipboard.writeText(textOf()).then(
      () => 'Copied',
      () => 'Copy failed',
    );
    setTimeout(() => (button.textContent = label), 1500);
  });
  return button;
};

const showTable = (table, sheet) => {
  sheet.append(...markTable(table));

  const rows = table.rows.map((row, y) =>
    make(
      'tr',
      {},
      ...row.map((cell, x) => {
        const text = cell?.text ?? '';
        const element = make('td', { textContent: text, className: text.length < 16 ? 'short' : '', tabIndex: x + y ? -1 : 0 });
        const boxes = boxesOf([cell]).map(({ left, right, top, bottom }) =>
          draw('rect', { x: left - 2, y: top - 1, width: right - left + 4, height: bottom - top + 2, class: 'source' }),
        );
        sheet.append(...boxes);
        if (boxes.length) {
          link(element, boxes);
        }
        return element;
      }),
    ),
  );
  const body = make('tbody', {}, ...rows);
  body.addEventListener('keydown', moveFocus);
  body.addEventListener('focusin', keepOneTabStop);
  const head = make('tr', {}, ...table.columns.map((name) => make('th', { scope: 'col', textContent: name })));

  return make(
    'article',
    {},
    make(
      'div',
      { className: 'tools' },
      make('span', { textContent: `${countOf(table.rows.length, 'row')}, ${countOf(table.columns.length, 'column')}` }),
      copyButton('CSV', () => csvOf(table)),
      copyButton('JSON', () => jsonOf(table)),
    ),
    make('div', { className: 'scroll' }, make('table', {}, make('thead', {}, head), body)),
  );
};

const showPage = ({ width, height, spans, tables }) => {
  const sheet = draw('svg', { viewBox: `0 0 ${width} ${height}`, role: 'img', 'aria-label': 'The text of the page, where gopdf found it' });
  sheet.style.setProperty('--ratio', width / height);
  sheet.append(
    ...spans
      .filter(({ text }) => text.trim())
      .map(({ x, y, width: length, size, text }) =>
        draw('text', { x, y, 'font-size': size, ...(length > 0 && { textLength: length, lengthAdjust: 'spacingAndGlyphs' }) }, text),
      ),
  );
  at('tables').replaceChildren(
    ...(tables.length
      ? tables.map((table) => showTable(table, sheet))
      : [make('p', { className: 'none', textContent: spans.length ? 'gopdf finds no table on this page.' : 'gopdf finds no text on this page. It may be a scan.' })]),
  );
  at('hint').hidden = !tables.length;
  at('sheet').replaceChildren(sheet);
  at('bench').hidden = false;
};

let openFile = {};
let turn = 0;

const openData = (data) => {
  held = data;
  return call('open', data);
};

const readPage = async (file, index) => {
  if (held !== file.data) {
    await openData(file.data);
  }
  const { value: page, ms } = await call('page', index);
  return { ...file, index, page, ms };
};

const show = (file) => {
  openFile = file;
  const { name, pages, index, page, ms } = file;
  showPage(page);
  at('place').textContent = `Page ${index + 1} of ${pages}`;
  at('pager').hidden = pages === 1;
  at('previous').disabled = index === 0;
  at('next').disabled = index === pages - 1;
  say(`${name}: ${countOf(page.tables.length, 'table')} on page ${index + 1}, read in ${ms < 1 ? 'under 1' : Math.round(ms)}\u00a0ms.`);
};

const attempt = async (name, work) => {
  const mine = ++turn;
  dropBusyReader();
  const latest = (promise) =>
    new Promise((resolve, reject) => {
      promise.then(
        (value) => mine === turn && resolve(value),
        (error) => mine === turn && reject(error),
      );
    });
  try {
    await work(latest);
  } catch (error) {
    at('bench').hidden ||= openFile.name !== name;
    say(`gopdf could not read ${name}: ${error.message}. Try another file.`, true);
  }
};

const read = (name, bytes) =>
  attempt(name, async (latest) => {
    say(`Loading gopdf (1.3 MB), then reading ${name}…`);
    const [buffer, worker] = await latest(Promise.all([bytes(), ready().catch(() => null)]));
    if (!worker) {
      say('gopdf did not load. Reload the page.', true);
      return;
    }
    say(`Reading ${name}…`);
    const data = new Uint8Array(buffer);
    const { value: pages } = await latest(openData(data));
    if (!pages) {
      throw new Error('it has no pages');
    }

    let best;
    for (let index = 0; index < pages && !best?.page.tables.length; index++) {
      const file = await latest(readPage({ name, pages, data }, index));
      best = file.page.tables.length ? file : (best ?? file);
      if (index % 25 === 24) {
        say(`Looking for a table in ${name}: page ${index + 1} of ${pages}`);
      }
    }
    show(best);
    if (pages > 1 && !best.page.tables.length) {
      say(`${name}: no table on any of ${pages} pages.`);
    }
  });

const turnPage = (step) =>
  attempt(openFile.name, async (latest) => show(await latest(readPage(openFile, openFile.index + step))));

const readFile = (file) => file && read(file.name, () => file.arrayBuffer());

at('previous').addEventListener('click', () => turnPage(-1));
at('next').addEventListener('click', () => turnPage(1));
at('file').addEventListener('change', ({ target }) => {
  readFile(target.files[0]);
  target.value = '';
});

const drag = (event) => {
  if (!event.dataTransfer?.types.includes('Files')) {
    return;
  }
  event.preventDefault();
  document.body.classList.toggle('dropping', event.type === 'dragover' || Boolean(event.relatedTarget));
  if (event.type === 'drop') {
    readFile(event.dataTransfer.files[0]);
  }
};
['dragover', 'dragleave', 'drop'].forEach((type) => addEventListener(type, drag));

read(SAMPLE, async () => (await fetch(SAMPLE)).arrayBuffer());
