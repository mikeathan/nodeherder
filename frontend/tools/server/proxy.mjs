/* eslint-disable no-console */
/*
 * Test-only HTTP/WebSocket router for the Playwright suite.
 *
 * The built app keeps its compiled API/WS origin at localhost:4110. Each worker owns a
 * Node mock on a different port and the page carries an `nh-e2e-worker` cookie. This
 * process forwards HTTP and WebSocket upgrades to the matching mock so page.request,
 * route.fetch() and the browser all see the same isolated state without rewriting test
 * URLs. It binds loopback only and is never part of a production image.
 */
import http from 'node:http';
import net from 'node:net';

const PORT = Number(process.env.NODEHERDER_PROXY_PORT ?? 4110);
// Defaults mirror frontend/e2e/support/ports.ts. Playwright passes these explicitly;
// the fallbacks keep a manually started proxy usable.
const MOCK_BASE_PORT = Number(process.env.NODEHERDER_MOCK_BASE_PORT ?? 4210);
const WORKER_STRIDE = Number(process.env.NODEHERDER_WORKER_STRIDE ?? 20);
const MAX_WORKER_INDEX = Number(process.env.NODEHERDER_MAX_WORKER_INDEX ?? 31);
const CORS_ORIGIN = process.env.NODEHERDER_MOCK_CORS_ORIGIN ?? 'http://localhost:4100';
const RUN_ID = process.env.NODEHERDER_E2E_RUN_ID ?? 'manual-proxy';

// Hop-by-hop headers belong to one connection; forwarding them can confuse Node's
// chunking/keep-alive handling.
const HOP_BY_HOP = new Set([
  'connection',
  'keep-alive',
  'proxy-authenticate',
  'proxy-authorization',
  'te',
  'trailer',
  'transfer-encoding',
  'upgrade',
]);

function forwardHeaders(headers) {
  const copy = { ...headers };
  for (const name of HOP_BY_HOP) delete copy[name];
  return copy;
}

/** Read the worker cookie without trusting an arbitrary large index. */
function workerIndex(request) {
  const cookie = request.headers.cookie ?? '';
  for (const part of cookie.split(';')) {
    const [name, value] = part.trim().split('=');
    if (name !== 'nh-e2e-worker') continue;
    const index = Number(value);
    if (Number.isInteger(index) && index >= 0 && index <= MAX_WORKER_INDEX) return index;
  }
  return undefined;
}

/** Mock port for the request's worker, or undefined when the page has no worker cookie. */
function targetPort(request) {
  const index = workerIndex(request);
  return index === undefined ? undefined : MOCK_BASE_PORT + index * WORKER_STRIDE;
}

const server = http.createServer((request, response) => {
  if (request.url === '/__proxy/health') {
    response.writeHead(200, { 'Content-Type': 'application/json' });
    response.end(JSON.stringify({ fixture: 'nodeherder-e2e-proxy', run_id: RUN_ID }));
    return;
  }
  // CORS preflight requests never carry cookies. Answer them locally; the real request
  // that follows is worker-routed by the cookie.
  if (request.method === 'OPTIONS') {
    response.writeHead(204, {
      'Access-Control-Allow-Origin': CORS_ORIGIN,
      'Access-Control-Allow-Credentials': 'true',
      'Access-Control-Allow-Headers': request.headers['access-control-request-headers'] ?? 'Content-Type',
      'Access-Control-Allow-Methods': request.headers['access-control-request-method'] ?? 'GET,POST,PUT,DELETE,OPTIONS',
      'Access-Control-Max-Age': '600',
      Vary: 'Origin',
    });
    response.end();
    return;
  }
  const port = targetPort(request);
  if (port === undefined) {
    response.writeHead(400, { 'Content-Type': 'application/json' });
    response.end(JSON.stringify({ error: 'missing_worker_cookie' }));
    return;
  }
  const upstream = http.request(
    {
      hostname: '127.0.0.1',
      port,
      path: request.url,
      method: request.method,
      headers: forwardHeaders(request.headers),
    },
    (upstreamResponse) => {
      response.writeHead(upstreamResponse.statusCode ?? 502, forwardHeaders(upstreamResponse.headers));
      upstreamResponse.pipe(response);
    }
  );
  upstream.setTimeout(30_000, () => upstream.destroy(new Error('upstream timeout')));
  upstream.on('error', (error) => {
    console.error(`[e2e-proxy] ${request.method} ${request.url}: ${error.message}`);
    if (response.headersSent) {
      response.destroy();
      return;
    }
    response.writeHead(502, { 'Content-Type': 'application/json' });
    response.end(JSON.stringify({ error: 'worker_unavailable' }));
  });
  request.on('aborted', () => upstream.destroy());
  request.pipe(upstream);
});

server.on('upgrade', (request, socket, head) => {
  const port = targetPort(request);
  if (port === undefined) {
    socket.end('HTTP/1.1 400 Bad Request\r\nContent-Length: 0\r\n\r\n');
    return;
  }
  const upstream = net.connect(port, '127.0.0.1', () => {
    const headers = Object.entries(request.headers)
      .map(([name, value]) => `${name}: ${Array.isArray(value) ? value.join(', ') : value}`)
      .join('\r\n');
    upstream.write(`${request.method} ${request.url} HTTP/1.1\r\n${headers}\r\n\r\n`);
    if (head?.length) upstream.write(head);
    socket.pipe(upstream);
    upstream.pipe(socket);
  });
  upstream.on('error', (error) => {
    console.error(`[e2e-proxy] upgrade ${request.url}: ${error.message}`);
    socket.destroy();
  });
  socket.on('error', () => upstream.destroy());
  socket.on('close', () => upstream.destroy());
});

// Loopback only. The documented CI/local toolchain resolves localhost to 127.0.0.1;
// a host that prefers ::1 must use a dual-stack listener or IPv4 URLs consistently.
server.listen(PORT, '127.0.0.1', () => {
  console.log(`[e2e-proxy] listening on 127.0.0.1:${PORT}, mock base ${MOCK_BASE_PORT}`);
});
