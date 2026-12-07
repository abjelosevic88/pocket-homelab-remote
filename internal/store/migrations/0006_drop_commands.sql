-- 0.7.0 added saved commands (0005_commands.sql); 0.7.1 took them out again
-- (a Smart button runs its commands in Pocket Devices itself). Drop the table
-- on boxes that ran 0.7.0; elsewhere there is nothing to drop.
DROP TABLE IF EXISTS commands;
