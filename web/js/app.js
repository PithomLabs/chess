import { Chess } from '/vendor/chess.js';

const GLYPHS = { p: '♟', n: '♞', b: '♝', r: '♜', q: '♛', k: '♚' };

const els = {
  board: document.getElementById('board'),
  promotion: document.getElementById('promotion'),
  statusLine: document.getElementById('status-line'),
  substatusLine: document.getElementById('substatus-line'),
  colorSelect: document.getElementById('color-select'),
  newGame: document.getElementById('new-game'),
  flipBoard: document.getElementById('flip-board'),
  engineSelect: document.getElementById('engine-select'),
  engineHint: document.getElementById('engine-hint'),
  downloadEngine: document.getElementById('download-engine'),
  downloadProgress: document.getElementById('download-progress'),
  downloadBar: document.getElementById('download-bar'),
  downloadMessage: document.getElementById('download-message'),
  engineDot: document.getElementById('engine-dot'),
  engineLabel: document.getElementById('engine-label'),
  errorBox: document.getElementById('error-box'),
};

const state = {
  token: document.querySelector('meta[name="chess-token"]').content,
  status: null,
  game: new Chess(),
  fen: null,
  orientation: 'w',
  selected: null,
  legal: [],
  pendingPromotion: null,
  errorTimer: null,
  busy: false,
  catalogueSig: '',
};

function humanBytes(n) {
  if (!n) return '';
  const units = ['B', 'KB', 'MB', 'GB'];
  let i = 0;
  while (n >= 1024 && i < units.length - 1) {
    n /= 1024;
    i++;
  }
  return `${i === 0 ? n : Math.round(n)} ${units[i]}`;
}

async function api(path, body) {
  const init = { method: 'GET' };
  if (body !== undefined) {
    init.method = 'POST';
    init.headers = { 'Content-Type': 'application/json', 'X-Chess-Token': state.token };
    init.body = JSON.stringify(body);
  }
  const res = await fetch(path, init);
  const data = await res.json().catch(() => ({}));
  if (!res.ok) throw new Error(data.error || `Request failed (HTTP ${res.status})`);
  return data;
}

async function refresh() {
  try {
    applyStatus(await api('/api/status'));
  } catch {
    els.substatusLine.textContent = 'Cannot reach the application. Is it still running?';
  }
}

function applyStatus(status) {
  const prev = state.status;
  state.status = status;
  const g = status.game;
  if (g.fen !== state.fen) {
    state.fen = g.fen;
    state.selected = null;
    state.legal = [];
    try {
      state.game.load(g.fen);
    } catch {
      /* keep the previous mirror if chess.js rejects the FEN */
    }
  }
  if (prev && prev.game.playerColor !== g.playerColor) {
    state.orientation = g.playerColor;
  }
  render();
}

function canHumanMove() {
  const g = state.status && state.status.game;
  return !!g && !g.gameOver && !g.engineThinking && g.turn === g.playerColor && !state.busy;
}

function squareColor(sq) {
  const file = sq.charCodeAt(0) - 97;
  const rank = Number(sq[1]);
  return (file + rank) % 2 === 1 ? 'dark' : 'light';
}

function render() {
  renderBoard();
  renderChrome();
}

function renderBoard() {
  if (!state.status) return;
  const g = state.status.game;
  const last = g.lastMove || '';
  els.board.innerHTML = '';
  for (let row = 0; row < 8; row++) {
    for (let col = 0; col < 8; col++) {
      const fileIdx = state.orientation === 'w' ? col : 7 - col;
      const rank = state.orientation === 'w' ? 8 - row : row + 1;
      const sq = 'abcdefgh'[fileIdx] + rank;
      const sqEl = document.createElement('div');
      sqEl.className = `square ${squareColor(sq)}`;
      sqEl.dataset.square = sq;
      if (state.selected === sq) sqEl.classList.add('selected');
      if (state.legal.includes(sq)) sqEl.classList.add(state.game.get(sq) ? 'capture' : 'target');
      if (last && (last.startsWith(sq) || last.slice(2, 4) === sq)) sqEl.classList.add('last-move');

      const piece = state.game.get(sq);
      if (piece) {
        const span = document.createElement('span');
        span.className = `piece ${piece.color === 'w' ? 'white' : 'black'}`;
        span.textContent = GLYPHS[piece.type];
        span.draggable = canHumanMove() && piece.color === g.playerColor;
        span.addEventListener('dragstart', (e) => {
          if (!span.draggable) {
            e.preventDefault();
            return;
          }
          selectSquare(sq);
          e.dataTransfer.setData('text/plain', sq);
          e.dataTransfer.effectAllowed = 'move';
        });
        sqEl.appendChild(span);
      }

      if (row === 7) {
        const c = document.createElement('span');
        c.className = 'coord file';
        c.textContent = sq[0];
        sqEl.appendChild(c);
      }
      if (col === 0) {
        const c = document.createElement('span');
        c.className = 'coord rank';
        c.textContent = sq[1];
        sqEl.appendChild(c);
      }

      sqEl.addEventListener('click', () => onSquareClick(sq));
      sqEl.addEventListener('dragover', (e) => {
        e.preventDefault();
        e.dataTransfer.dropEffect = 'move';
      });
      sqEl.addEventListener('drop', (e) => {
        e.preventDefault();
        const from = e.dataTransfer.getData('text/plain') || state.selected;
        if (from) tryMove(from, sq);
      });
      els.board.appendChild(sqEl);
    }
  }
}

function onSquareClick(sq) {
  if (!canHumanMove() || state.pendingPromotion) return;
  if (state.selected) {
    if (sq === state.selected) {
      clearSelection();
      return;
    }
    if (state.legal.includes(sq)) {
      tryMove(state.selected, sq);
      return;
    }
    const piece = state.game.get(sq);
    if (piece && piece.color === state.status.game.playerColor) {
      selectSquare(sq);
      return;
    }
    clearSelection();
    return;
  }
  const piece = state.game.get(sq);
  if (piece && piece.color === state.status.game.playerColor) selectSquare(sq);
}

function selectSquare(sq) {
  state.selected = sq;
  state.legal = state.game.moves({ square: sq, verbose: true }).map((m) => m.to);
  renderBoard();
}

function clearSelection() {
  state.selected = null;
  state.legal = [];
  renderBoard();
}

function tryMove(from, to) {
  const candidates = state.game.moves({ square: from, verbose: true }).filter((m) => m.to === to);
  if (candidates.length === 0) {
    clearSelection();
    return;
  }
  if (candidates[0].isPromotion()) {
    showPromotion(from, to);
    return;
  }
  submitMove(from, to, '');
}

function showPromotion(from, to) {
  state.pendingPromotion = { from, to };
  const color = state.status.game.playerColor;
  els.promotion.innerHTML = '';
  for (const type of ['q', 'r', 'b', 'n']) {
    const b = document.createElement('button');
    b.type = 'button';
    b.className = color === 'w' ? 'white' : 'black';
    b.textContent = GLYPHS[type];
    b.addEventListener('click', () => submitMove(from, to, type));
    els.promotion.appendChild(b);
  }
  els.promotion.classList.remove('hidden');
}

async function submitMove(from, to, promotion) {
  state.pendingPromotion = null;
  els.promotion.classList.add('hidden');
  state.busy = true;
  try {
    await api('/api/game/move', { from, to, promotion });
  } catch (err) {
    showError(err.message);
  } finally {
    state.busy = false;
    state.selected = null;
    state.legal = [];
    await refresh();
  }
}

function syncEngineSelect(e, engines, updateRunning) {
  const sig = engines.map((x) => [x.id, x.installed ? x.version || '1' : '0', x.sizeBytes || 0].join(':')).join('|');
  if (sig !== state.catalogueSig) {
    state.catalogueSig = sig;
    const prev = document.activeElement === els.engineSelect ? els.engineSelect.value : null;
    els.engineSelect.innerHTML = '';
    for (const x of engines) {
      const opt = document.createElement('option');
      opt.value = x.id;
      opt.textContent = x.installed ? x.name : `${x.name} — not installed`;
      els.engineSelect.appendChild(opt);
    }
    if (prev) els.engineSelect.value = prev;
  }
  if (document.activeElement !== els.engineSelect) {
    els.engineSelect.value = e.selectedId || '';
  }
  els.engineSelect.disabled = !!updateRunning;
}

function renderEngineHint(e, sel, act, activeName, selName) {
  let msg = '';
  if (e.pendingRestart) msg = `${activeName} update ready — starts next game`;
  else if (sel && act && sel.id !== act.id) {
    msg = sel.installed
      ? `${selName} from next game · now playing ${activeName}`
      : `${selName} not installed — playing ${activeName}`;
  } else if (sel && !sel.installed) msg = `${selName} not installed`;
  if (msg || !sel) {
    els.engineHint.textContent = msg;
    return;
  }
  els.engineHint.textContent = '';
  els.engineHint.append(document.createTextNode(`${selName} · ${sel.licence} · `));
  const link = document.createElement('a');
  link.href = sel.sourceUrl;
  link.target = '_blank';
  link.rel = 'noreferrer';
  link.textContent = 'source';
  els.engineHint.appendChild(link);
}

function renderChrome() {
  if (!state.status) return;
  const g = state.status.game;
  const e = state.status.engine;
  const engines = e.engines || [];
  const sel = engines.find((x) => x.id === e.selectedId) || null;
  const act = engines.find((x) => x.id === e.id) || null;
  const activeName = act?.name || sel?.name || 'Engine';
  const selName = sel?.name || activeName;
  const u = e.update || {};

  let status;
  if (g.gameOver) status = g.resultText || 'Game over.';
  else if (g.turn === g.playerColor) status = g.inCheck ? 'Your turn — check!' : 'Your turn';
  else if (g.engineThinking) status = `${activeName} is thinking…`;
  else status = `${activeName}'s turn`;
  els.statusLine.textContent = status;

  const subs = [];
  subs.push(g.playerColor === 'w' ? 'You are White' : 'You are Black');
  if (g.gameOver) subs.push(`Moves played: ${g.moveCount}`);
  els.substatusLine.textContent = subs.join(' · ');

  els.engineDot.className = 'dot';
  if (u.running) {
    els.engineDot.classList.add('busy');
    els.engineLabel.textContent = `Getting ${selName}…`;
  } else if (!e.installed) {
    els.engineDot.classList.add('bad');
    els.engineLabel.textContent = `${activeName} not installed`;
  } else if (g.engineThinking) {
    els.engineDot.classList.add('busy');
    els.engineLabel.textContent = `${e.name || activeName} thinking`;
  } else if (e.lastError) {
    els.engineDot.classList.add('bad');
    els.engineLabel.textContent = 'Engine error';
  } else {
    els.engineDot.classList.add('ready');
    els.engineLabel.textContent = `${e.name || activeName} ready`;
  }

  syncEngineSelect(e, engines, u.running);
  els.downloadProgress.classList.toggle('hidden', !u.running && u.stage !== 'error');
  els.downloadBar.style.width = `${Math.max(0, Math.min(100, u.percent || 0))}%`;
  els.downloadMessage.textContent = u.message || '';
  els.downloadEngine.disabled = !!u.running;
  els.downloadEngine.textContent = u.running
    ? `Getting ${selName}…`
    : !sel?.installed
      ? `Download ${selName}${sel?.sizeBytes ? ` · ${humanBytes(sel.sizeBytes)}` : ''}`
      : `Update ${selName}`;
  renderEngineHint(e, sel, act, activeName, selName);
}

function showError(message) {
  els.errorBox.textContent = message;
  els.errorBox.classList.remove('hidden');
  clearTimeout(state.errorTimer);
  state.errorTimer = setTimeout(() => els.errorBox.classList.add('hidden'), 8000);
}

els.newGame.addEventListener('click', async () => {
  const playerColor = els.colorSelect.value;
  state.orientation = playerColor;
  try {
    await api('/api/game/new', { playerColor });
  } catch (err) {
    showError(err.message);
  }
  await refresh();
});

els.flipBoard.addEventListener('click', () => {
  state.orientation = state.orientation === 'w' ? 'b' : 'w';
  renderBoard();
});

els.engineSelect.addEventListener('change', async () => {
  try {
    applyStatus(await api('/api/engine/select', { engineId: els.engineSelect.value }));
  } catch (err) {
    showError(err.message);
    await refresh();
  }
});

els.downloadEngine.addEventListener('click', async () => {
  try {
    await api('/api/engine/update', {});
  } catch (err) {
    showError(err.message);
  }
  await refresh();
});

refresh();
setInterval(refresh, 500);
document.addEventListener('visibilitychange', () => {
  if (!document.hidden) refresh();
});
