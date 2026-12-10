-- Authorization codes remember the approving person, so the grant belongs to them (FR-107).
ALTER TABLE oauth_code ADD COLUMN account_id INTEGER REFERENCES account (id);
