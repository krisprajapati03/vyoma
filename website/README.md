# Vyoma website

Landing page + lead form. Static HTML/CSS/JS, plus one serverless function (`api/lead.js`) that sends
each form submit to the Vyoma CRM (`POST /api/marketing/leads/capture`, source = `website`).
The leads show up in CRM -> Leads, and in Reports by source / campaign.

## Run locally
    npx vercel dev          # serves the page and /api/lead
Without env vars the form shows a "please call us" message; the missing name is in the server log (`[lead] ...`).

## Go live (Vercel)
1. Render (API): set `MARKETING_SERVICE_TOKEN` (16+ chars). Without it the capture route is off.
2. Vercel -> New Project -> import this repo -> **Root Directory = `website`**, framework "Other".
3. Vercel env vars: `MARKETING_SERVICE_TOKEN` (same value), `LEAD_API_URL` (your backend URL; required).
4. Add your domain. Then replace `vyoma.in` in `robots.txt` and `sitemap.xml` with it.
5. Fill `CONTACT` at the top of `script.js` (phone / WhatsApp / email) to show direct contact buttons.
6. Submit a test lead and confirm it appears in CRM -> Leads.

## Ad campaigns
Use links like `/?utm_source=google&utm_medium=cpc&utm_campaign=diwali`; they are saved with the lead.

## Note
The Render free plan sleeps; the first form submit after idle can take ~50s. Use a ping on `/health` or a paid plan.
