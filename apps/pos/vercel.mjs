// Vercel project config. The backend URL is NOT written in code: set API_URL in
// Vercel -> Project -> Settings -> Environment Variables (example: https://your-api.onrender.com), then redeploy.
const api = (process.env.API_URL || '').replace(/\/+$/, '')
if (!api) throw new Error('API_URL environment variable is not set for this Vercel project')

export const config = {
  framework: 'vite',
  installCommand: 'cd ../.. && npm install',
  buildCommand: 'npm run build',
  outputDirectory: 'dist',
  rewrites: [
    { source: '/api/:path*', destination: `${api}/api/:path*` },
    { source: '/((?!api/).*)', destination: '/index.html' },
  ],
}
