CREATE TABLE users (
 id TEXT PRIMARY KEY, token_hash TEXT UNIQUE NOT NULL, device TEXT,
 active INTEGER NOT NULL DEFAULT 1, expires INTEGER NOT NULL,
 seconds_left INTEGER NOT NULL, answers_left INTEGER NOT NULL
);
CREATE TABLE daily(day TEXT PRIMARY KEY, seconds INTEGER NOT NULL, answers INTEGER NOT NULL);
CREATE TABLE requests (
 user_id TEXT REFERENCES users(id), request_id TEXT NOT NULL,
 stamp INTEGER DEFAULT (unixepoch()), seconds INTEGER NOT NULL, answers INTEGER NOT NULL,
 PRIMARY KEY(user_id,request_id)
);
CREATE INDEX recent ON requests(user_id,stamp);
CREATE TRIGGER charge AFTER INSERT ON requests BEGIN
 UPDATE users SET seconds_left=seconds_left-NEW.seconds, answers_left=answers_left-NEW.answers WHERE id=NEW.user_id;
 INSERT INTO daily VALUES(date('now'), NEW.seconds, NEW.answers)
 ON CONFLICT(day) DO UPDATE SET seconds=seconds+NEW.seconds,answers=answers+NEW.answers;
END;
