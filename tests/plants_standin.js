// Stand-in for the AMR Health servers of several plants, for the plant list page test (tests\plants_page.js).
// It only says who it is and that it has no robots; it holds no plant data.
//   node tests\plants_standin.js <port> <plant name>     a server that answers as that plant
//   node tests\plants_standin.js <port> silent           takes the connection and never answers (an unreachable plant)
const http = require('http'), net = require('net');
const [port, plant = 'Test'] = process.argv.slice(2);
if (plant === 'silent') {
  net.createServer(() => { }).listen(+port, '127.0.0.1', () => console.log('silent stand-in on 127.0.0.1:' + port));
} else {
  http.createServer((req, res) => {
    const u = new URL(req.url, 'http://x'), send = (code, obj) => { res.writeHead(code, { 'Content-Type': 'application/json' }); res.end(JSON.stringify(obj)); };
    if (u.pathname === '/api/health') return send(200, { version: '0.7.74', site_scope: plant, service: 'amr-health' });
    if (u.pathname === '/api/amr/fleet') return send(200, []);
    send(404, { error: 'not found' });
  }).listen(+port, '127.0.0.1', () => console.log('stand-in AMR Health for ' + plant + ' on http://127.0.0.1:' + port));
}
