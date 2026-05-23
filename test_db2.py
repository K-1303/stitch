import sqlite3
import time

conn = sqlite3.connect(':memory:')
conn.execute("""
CREATE TABLE tasks (
    id TEXT PRIMARY KEY,
    workflow_id TEXT,
    tenant_id TEXT,
    name TEXT,
    status TEXT,
    depends_on TEXT,
    scheduled_at INTEGER
);
""")
conn.execute("INSERT INTO tasks VALUES ('1', 'wf1', 't1', 'research_topic', 'completed', '', 0);")
conn.execute("INSERT INTO tasks VALUES ('2', 'wf1', 't1', 'write_draft', 'pending', 'research_topic', 0);")

cursor = conn.execute("""
SELECT name FROM tasks t 
WHERE t.status = 'pending' AND t.tenant_id = 't1' AND t.scheduled_at <= 100
AND (t.depends_on = '' OR NOT EXISTS (
    SELECT 1 FROM tasks t2 
    WHERE t2.workflow_id = t.workflow_id 
    AND t2.status != 'completed' 
    AND ',' || t.depends_on || ',' LIKE '%,' || t2.name || ',%'
))
ORDER BY t.scheduled_at ASC LIMIT 1
""")
print(cursor.fetchall())
