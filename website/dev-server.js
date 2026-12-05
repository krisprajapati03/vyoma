// Local preview: node dev-server.js [port]  -> http://localhost:5190 (serves the site and /api/lead like Vercel does)
const http = require('http'), fs = require('fs'), path = require('path');
const port = +process.argv[2] || 5190;
const types = { '.html': 'text/html; charset=utf-8', '.css': 'text/css', '.js': 'text/javascript', '.svg': 'image/svg+xml', '.txt': 'text/plain', '.xml': 'application/xml' };
try { for (const l of fs.readFileSync('.env', 'utf8').split('\n')) { const m = l.match(/^\s*([A-Z_]+)=(.*)$/); if (m && !process.env[m[1]]) process.env[m[1]] = m[2].trim(); } } catch {}
const lead = require('./api/lead.js');

http.createServer((req, res) => {
  const url = req.url.split('?')[0];
  if (url === '/api/lead') {
    let body = ''; req.on('data', (c) => (body += c));
    req.on('end', () => {
      try { req.body = JSON.parse(body || '{}'); } catch { req.body = {}; }
      res.status = (c) => { res.statusCode = c; return res; };
      res.json = (o) => { res.setHeader('Content-Type', 'application/json'); res.end(JSON.stringify(o)); };
      lead(req, res);
    });
    return;
  }
  const file = path.join(__dirname, url === '/' ? 'index.html' : decodeURIComponent(url));
  if (!file.startsWith(__dirname) || !fs.existsSync(file) || fs.statSync(file).isDirectory()) { res.statusCode = 404; return res.end('Not found'); }
  res.setHeader('Content-Type', types[path.extname(file)] || 'application/octet-stream');
  fs.createReadStream(file).pipe(res);
}).listen(port, () => console.log('Vyoma website on http://localhost:' + port));
