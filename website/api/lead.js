// Vercel serverless function: website form -> Vyoma CRM (POST /api/marketing/leads/capture).
// The service token stays here on the server; the browser never sees it.

const API = (process.env.LEAD_API_URL || 'https://galavpos.onrender.com').replace(/\/+$/, '');
const TOKEN = process.env.MARKETING_SERVICE_TOKEN || '';

const hits = new Map(); // tiny per-instance rate limit: 5 submits / 10 min / IP
function limited(ip) {
  const now = Date.now();
  const arr = (hits.get(ip) || []).filter((t) => now - t < 600000);
  arr.push(now);
  hits.set(ip, arr);
  if (hits.size > 5000) hits.clear();
  return arr.length > 5;
}

const s = (v, n) => String(v ?? '').trim().replace(/\s+/g, ' ').slice(0, n);

module.exports = async (req, res) => {
  res.setHeader('Cache-Control', 'no-store');
  if (req.method !== 'POST') return res.status(405).json({ error: 'method not allowed' });
  if (!TOKEN) return res.status(503).json({ error: 'form is not configured yet' });

  const ip = String(req.headers['x-forwarded-for'] || '').split(',')[0].trim() || 'unknown';
  const b = typeof req.body === 'object' && req.body ? req.body : {};

  if (b.company_site) return res.status(200).json({ ok: true }); // honeypot: pretend success
  if (limited(ip)) return res.status(429).json({ error: 'Too many tries. Please call us or try again later.' });

  const needs = Array.isArray(b.needs) ? b.needs.map((x) => s(x, 40)).filter(Boolean).slice(0, 12) : [];
  const notes = [
    needs.length ? 'Needs: ' + needs.join(', ') : '',
    b.outlets ? 'Outlets: ' + s(b.outlets, 20) : '',
    b.business_type ? 'Type: ' + s(b.business_type, 40) : '',
    s(b.message, 500),
  ].filter(Boolean).join(' | ');

  const payload = {
    business_name: s(b.business_name, 120),
    contact_name: s(b.contact_name, 80),
    phone: s(b.phone, 20),
    email: s(b.email, 120),
    city: s(b.city, 60),
    source: 'website',
    utm_source: s(b.utm_source, 80),
    utm_medium: s(b.utm_medium, 80),
    utm_campaign: s(b.utm_campaign, 120),
    message: notes.slice(0, 1000),
  };

  try {
    const r = await fetch(API + '/api/marketing/leads/capture', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json', 'X-Service-Token': TOKEN },
      body: JSON.stringify(payload),
      signal: AbortSignal.timeout(50000), // Render free plan can take ~50s to wake up
    });
    const data = await r.json().catch(() => ({}));
    if (r.ok) return res.status(200).json({ ok: true });
    if (r.status === 400) return res.status(400).json({ error: data.error || 'Please check the details' });
    return res.status(502).json({ error: 'Could not save right now. Please try again in a minute.' });
  } catch {
    return res.status(502).json({ error: 'Could not reach the server. Please try again in a minute.' });
  }
};
