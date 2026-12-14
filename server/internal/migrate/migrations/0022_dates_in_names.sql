-- Files read before a date in their name counted are read again by the background pass.
DELETE FROM photo_facts WHERE taken_at IS NULL;
