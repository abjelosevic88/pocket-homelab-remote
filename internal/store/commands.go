package store

import "context"

// Command is a shell command saved on one of a person's machines.
type Command struct {
	ID          int64  `json:"id"`
	UserID      int64  `json:"-"`
	MachineID   int64  `json:"machine_id"`
	MachineName string `json:"machine_name"`
	Name        string `json:"name"`
	Command     string `json:"command"`
	TimeoutS    int    `json:"timeout_s"`
	Sort        int    `json:"sort"`
	LastRunAt   string `json:"last_run_at"`
	LastOK      bool   `json:"last_ok"`
	LastExit    int    `json:"last_exit"`
	LastOutput  string `json:"last_output"`
	LastBy      string `json:"last_by"`
	CreatedAt   string `json:"created_at"`
	UpdatedAt   string `json:"updated_at"`
}

const commandCols = `c.id, c.user_id, c.machine_id, COALESCE(m.name, ''), c.name, c.command, c.timeout_s, c.sort,
	c.last_run_at, c.last_ok, c.last_exit, c.last_output, c.last_by, c.created_at, c.updated_at`

const commandFrom = ` FROM commands c LEFT JOIN machines m ON m.id = c.machine_id AND m.user_id = c.user_id `

func scanCommand(sc interface{ Scan(...any) error }) (Command, error) {
	var c Command
	var ok int
	err := sc.Scan(&c.ID, &c.UserID, &c.MachineID, &c.MachineName, &c.Name, &c.Command, &c.TimeoutS, &c.Sort,
		&c.LastRunAt, &ok, &c.LastExit, &c.LastOutput, &c.LastBy, &c.CreatedAt, &c.UpdatedAt)
	c.LastOK = ok == 1
	return c, err
}

// ListCommands returns a person's saved commands, of one machine when
// machineID > 0, by machine then by their order.
func (s *Store) ListCommands(ctx context.Context, uid, machineID int64) ([]Command, error) {
	q := `SELECT ` + commandCols + commandFrom + `WHERE c.user_id = ?`
	args := []any{uid}
	if machineID > 0 {
		q += ` AND c.machine_id = ?`
		args = append(args, machineID)
	}
	rows, err := s.DB.QueryContext(ctx, q+` ORDER BY m.name COLLATE NOCASE, c.sort, c.name COLLATE NOCASE`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Command{}
	for rows.Next() {
		c, err := scanCommand(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// GetCommand returns one of a person's commands (someone else's = ErrNotFound).
func (s *Store) GetCommand(ctx context.Context, uid, id int64) (Command, error) {
	c, err := scanCommand(s.DB.QueryRowContext(ctx, `SELECT `+commandCols+commandFrom+`WHERE c.user_id = ? AND c.id = ?`, uid, id))
	return c, notFound(err)
}

// CreateCommand saves a new command on a machine.
func (s *Store) CreateCommand(ctx context.Context, uid int64, c *Command) error {
	now := Now()
	res, err := s.DB.ExecContext(ctx, `INSERT INTO commands (user_id, machine_id, name, command, timeout_s, sort, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)`, uid, c.MachineID, c.Name, c.Command, c.TimeoutS, c.Sort, now, now)
	if err != nil {
		return err
	}
	c.ID, _ = res.LastInsertId()
	return nil
}

// UpdateCommand changes a command's name, text, time limit and order.
func (s *Store) UpdateCommand(ctx context.Context, uid int64, c *Command) error {
	res, err := s.DB.ExecContext(ctx, `UPDATE commands SET name = ?, command = ?, timeout_s = ?, sort = ?, updated_at = ?
		WHERE user_id = ? AND id = ?`, c.Name, c.Command, c.TimeoutS, c.Sort, Now(), uid, c.ID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// DeleteCommand removes a command.
func (s *Store) DeleteCommand(ctx context.Context, uid, id int64) error {
	res, err := s.DB.ExecContext(ctx, `DELETE FROM commands WHERE user_id = ? AND id = ?`, uid, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// DeleteMachineCommands removes the commands of a deleted machine.
func (s *Store) DeleteMachineCommands(ctx context.Context, uid, machineID int64) error {
	_, err := s.DB.ExecContext(ctx, `DELETE FROM commands WHERE user_id = ? AND machine_id = ?`, uid, machineID)
	return err
}

// CommandRan records the outcome of a command's last run.
func (s *Store) CommandRan(ctx context.Context, uid, id int64, at string, ok bool, exit int, output, by string) error {
	o := 0
	if ok {
		o = 1
	}
	_, err := s.DB.ExecContext(ctx, `UPDATE commands SET last_run_at = ?, last_ok = ?, last_exit = ?, last_output = ?, last_by = ?
		WHERE user_id = ? AND id = ?`, at, o, exit, output, by, uid, id)
	return err
}
