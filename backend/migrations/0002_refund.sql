ALTER TABLE requests ADD COLUMN failed INTEGER NOT NULL DEFAULT 0;
CREATE TRIGGER refund AFTER UPDATE OF failed ON requests
WHEN OLD.failed=0 AND NEW.failed=1 BEGIN
 UPDATE users SET seconds_left=seconds_left+NEW.seconds, answers_left=answers_left+NEW.answers WHERE id=NEW.user_id;
 UPDATE daily SET seconds=seconds-NEW.seconds,answers=answers-NEW.answers WHERE day=date(NEW.stamp,'unixepoch');
END;
