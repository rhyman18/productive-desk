package migrations

import "go.laravel.com/db"

var All = []db.Migration{
	{Name: "2026_12_11_023841_create_pomodoro_states_table", Run: createPomodoroStatesTable},
}
