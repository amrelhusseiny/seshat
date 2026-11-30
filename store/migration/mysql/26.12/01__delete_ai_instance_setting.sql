-- The AI setting is removed from the product. Deleting the row removes the
-- configured providers and their API keys with it.
DELETE FROM system_setting WHERE name = 'AI';
