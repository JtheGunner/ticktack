-- A rule suggestion of review that the user rejected: this repository is never
-- suggested for this ticket again. It touches no other table.
CREATE TABLE rejected_rule_suggestions (
    repo        TEXT    NOT NULL,
    ticket      TEXT    NOT NULL,
    rejected_at INTEGER NOT NULL,
    PRIMARY KEY (repo, ticket)
);
