-- Short links are pages of YouTube, not a site of their own.
DELETE FROM links a USING links b WHERE a.site = 'youtu.be' AND b.site = 'youtube.com' AND a.item_id = b.item_id;
UPDATE links SET site = 'youtube.com' WHERE site = 'youtu.be';
UPDATE history SET site = 'youtube.com' WHERE site = 'youtu.be';
