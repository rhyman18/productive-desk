package migrations

import "go.laravel.com/db"

var All = []db.Migration{
	{Name: "2026_12_11_023841_create_pomodoro_states_table", Run: createPomodoroStatesTable},
	{Name: "2026_12_11_024303_create_tasks_table", Run: createTasksTable},
	{Name: "2026_12_11_024305_create_done_tasks_table", Run: createDoneTasksTable},
	{Name: "2026_12_11_024308_create_today_lists_table", Run: createTodayListsTable},
	{Name: "2026_12_11_024531_create_notes_table", Run: createNotesTable},
	{Name: "2026_12_11_024647_create_ssh_hosts_table", Run: createSshHostsTable},
	{Name: "2026_12_11_024952_create_google_tokens_table", Run: createGoogleTokensTable},
	{Name: "2026_12_11_040000_add_day_index_to_done_tasks_table", Run: addDayIndexToDoneTasksTable},
	{Name: "2026_12_29_041621_drop_ssh_hosts_table", Run: dropSshHostsTable},
}
