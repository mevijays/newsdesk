-- Milestone 4: a featured image is one of the profile's pictures. Earlier
-- versions could keep the ID of a picture removed at the same moment; such a
-- story could not be sent. The store now drops the link instead, see writeText.
UPDATE posts SET featured_media_id = ''
WHERE featured_media_id <> ''
  AND NOT EXISTS (SELECT 1 FROM media WHERE media.id = posts.featured_media_id AND media.profile_id = posts.profile_id);
