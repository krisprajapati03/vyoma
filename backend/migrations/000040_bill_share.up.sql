-- A paid bill can be sent to the customer on WhatsApp as a link. The link carries a long random token
-- (not the bill id), so it cannot be guessed. Made only when the cashier presses "Send on WhatsApp".
ALTER TABLE bills ADD COLUMN share_token text UNIQUE;
