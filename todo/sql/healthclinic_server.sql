/*
    OPTIONAL instance objects, run in master as sysadmin after the three
    database topics. Set @DatabaseName once below; all target bindings reuse it.
    Reruns reuse existing names; this is not globally atomic, so inspect partial
    optional recipes after failure. No broad/automatic cleanup is performed.
    New login, trigger, audits, XEvents, Agent job/schedule/operator/alert are
    disabled/stopped; no mail, backup or linked-server query is executed.
    Resource Governor/topology/EKM remain explicitly opt-in below.
    Existing built-in endpoints already cover the Endpoints node.
    The linked-server entry is metadata only; no default/public login mapping.
    MSOLEDBSQL must already be installed.
    Two roles suffice: A_Role owns B_Parent and belongs to it; the login is a
    member of A_Role. Ownership and membership are different relationships.
    SQL Server cannot map a WITHOUT LOGIN user; clinic_z_login supplies User Mapping.
    Cleanup is explicit: remove this script's exact names, not shared objects.
    Remove role memberships, then B_Parent (and legacy C_Child) before A_Role;
    detach the login's credential before dropping the login.
*/
SET NOCOUNT ON;
SET XACT_ABORT ON;
SET ANSI_NULLS ON;
SET QUOTED_IDENTIFIER ON;
DECLARE @DatabaseName sysname = N'HealthClinic';
IF DB_NAME() <> N'master'
    THROW 51000, 'Run the instance fixture in master.', 1;
IF CONVERT(int, SERVERPROPERTY('EngineEdition')) NOT IN (2, 3, 4)
    THROW 51000, 'This script is for a SQL Server instance only.', 1;
IF IS_SRVROLEMEMBER(N'sysadmin') <> 1
    THROW 51000, 'The optional instance fixture requires sysadmin.', 1;
IF DB_ID(@DatabaseName) IS NULL
    THROW 51000, 'Install the shared fixture in @DatabaseName first.', 1;
IF EXISTS (SELECT 1 FROM sys.sql_logins WHERE name=N'HealthClinicDemoLogin' AND is_disabled=0)
    THROW 51000, 'The fixture login is enabled; refusing to alter an active login.', 1;

DECLARE @Database nvarchar(258) = QUOTENAME(@DatabaseName);
DECLARE @Sql nvarchar(max);
EXEC(N'USE ' + @Database + N';
IF OBJECT_ID(N''reporting.usp_RefreshPatientSummary'',N''P'') IS NULL
    OR DATABASE_PRINCIPAL_ID(N''clinic_reader_user'') IS NULL
    THROW 51000, ''The selected database is not the HealthClinic fixture.'', 1;
IF EXISTS (SELECT 1 FROM sys.database_principals AS u
    WHERE (u.name=N''clinic_z_login'' AND (u.authentication_type<>1
        OR EXISTS (SELECT 1 FROM sys.server_principals AS l
                   WHERE l.sid=u.sid AND l.name<>N''HealthClinicDemoLogin'')))
       OR (u.sid=SUSER_SID(N''HealthClinicDemoLogin'') AND u.name<>N''clinic_z_login''))
    THROW 51000, ''The fixture login/user is mapped to a different principal.'', 1;');

DECLARE @AuditDirectory nvarchar(4000) =
    CONVERT(nvarchar(4000), SERVERPROPERTY('InstanceDefaultLogPath'));
DECLARE @BackupDirectory nvarchar(4000) =
    COALESCE(CONVERT(nvarchar(4000), SERVERPROPERTY('InstanceDefaultBackupPath')),
             CONVERT(nvarchar(4000), SERVERPROPERTY('InstanceDefaultDataPath')));
IF @AuditDirectory IS NULL OR @BackupDirectory IS NULL
    THROW 51000, 'Choose valid server audit/backup directories before creating instance objects.', 1;
DECLARE @Password nvarchar(128) = N'Hc!9' + CONVERT(nvarchar(64), CRYPT_GEN_RANDOM(32), 2);
IF SUSER_ID(N'HealthClinicDemoLogin') IS NULL
EXEC(N'CREATE LOGIN [HealthClinicDemoLogin] WITH PASSWORD=N''' + @Password
    + N''', CHECK_POLICY=ON, DEFAULT_DATABASE=' + @Database + N';');
ALTER LOGIN [HealthClinicDemoLogin] DISABLE;
IF SUSER_ID(N'HealthClinicDemoA_Role') IS NULL CREATE SERVER ROLE [HealthClinicDemoA_Role] AUTHORIZATION [HealthClinicDemoLogin];
IF SUSER_ID(N'HealthClinicDemoB_Parent') IS NULL CREATE SERVER ROLE [HealthClinicDemoB_Parent] AUTHORIZATION [HealthClinicDemoA_Role];
IF EXISTS (SELECT 1 FROM sys.server_principals WHERE name=N'HealthClinicDemoB_Parent'
           AND owning_principal_id<>SUSER_ID(N'HealthClinicDemoA_Role'))
    ALTER AUTHORIZATION ON SERVER ROLE::HealthClinicDemoB_Parent TO HealthClinicDemoA_Role;
IF NOT EXISTS (SELECT 1 FROM sys.server_role_members WHERE role_principal_id=SUSER_ID(N'HealthClinicDemoB_Parent') AND member_principal_id=SUSER_ID(N'HealthClinicDemoA_Role'))
    ALTER SERVER ROLE [HealthClinicDemoB_Parent] ADD MEMBER [HealthClinicDemoA_Role];
IF NOT EXISTS (SELECT 1 FROM sys.server_role_members WHERE role_principal_id=SUSER_ID(N'HealthClinicDemoA_Role') AND member_principal_id=SUSER_ID(N'HealthClinicDemoLogin'))
    ALTER SERVER ROLE [HealthClinicDemoA_Role] ADD MEMBER [HealthClinicDemoLogin];
GRANT VIEW ANY DATABASE TO [HealthClinicDemoA_Role];
GRANT CONNECT SQL TO [HealthClinicDemoLogin];
DENY ALTER ANY LOGIN TO [HealthClinicDemoLogin];
IF NOT EXISTS (SELECT 1 FROM sys.credentials WHERE name=N'HealthClinicDemoCredential')
    CREATE CREDENTIAL [HealthClinicDemoCredential] WITH IDENTITY = N'HealthClinic metadata fixture';
IF NOT EXISTS (SELECT 1 FROM sys.server_principal_credentials WHERE principal_id=SUSER_ID(N'HealthClinicDemoLogin')
               AND credential_id=(SELECT credential_id FROM sys.credentials WHERE name=N'HealthClinicDemoCredential'))
    ALTER LOGIN [HealthClinicDemoLogin] ADD CREDENTIAL [HealthClinicDemoCredential];

SET @Sql=N'CREATE OR ALTER TRIGGER [HealthClinicDemoDDL] ON ALL SERVER FOR CREATE_DATABASE
AS
BEGIN
    SET NOCOUNT ON;
    IF EVENTDATA().value(''(/EVENT_INSTANCE/DatabaseName)[1]'', ''sysname'') = N'''
    + REPLACE(@DatabaseName, N'''', N'''''') + N'''
        PRINT N''HealthClinic database DDL observed.'';
END;';
EXEC(@Sql);
DISABLE TRIGGER [HealthClinicDemoDDL] ON ALL SERVER;

SET @Sql=N'CREATE SERVER AUDIT [HealthClinicDemoAudit] TO FILE
    (FILEPATH=N''' + REPLACE(@AuditDirectory, N'''', N'''''') + N''')
    WITH (ON_FAILURE=CONTINUE);';
IF NOT EXISTS (SELECT 1 FROM sys.server_audits WHERE name=N'HealthClinicDemoAudit') EXEC(@Sql);
IF NOT EXISTS (SELECT 1 FROM sys.server_audit_specifications WHERE name=N'HealthClinicDemoServerSpec')
CREATE SERVER AUDIT SPECIFICATION [HealthClinicDemoServerSpec]
    FOR SERVER AUDIT [HealthClinicDemoAudit] ADD (FAILED_LOGIN_GROUP) WITH (STATE=OFF);

EXEC(N'USE ' + @Database + N';
IF DATABASE_PRINCIPAL_ID(N''clinic_z_login'') IS NULL
    CREATE USER [clinic_z_login] FOR LOGIN [HealthClinicDemoLogin];
ELSE IF EXISTS (SELECT 1 FROM sys.database_principals WHERE name=N''clinic_z_login''
               AND sid<>SUSER_SID(N''HealthClinicDemoLogin''))
    ALTER USER [clinic_z_login] WITH LOGIN=[HealthClinicDemoLogin];
IF NOT EXISTS (SELECT 1 FROM sys.database_role_members
    WHERE role_principal_id=DATABASE_PRINCIPAL_ID(N''clinic_reader'')
      AND member_principal_id=DATABASE_PRINCIPAL_ID(N''clinic_z_login''))
    ALTER ROLE [clinic_reader] ADD MEMBER [clinic_z_login];
GRANT CONNECT TO [clinic_z_login];
GRANT SELECT ON OBJECT::reporting.CurrentInvoices TO [clinic_z_login];
IF NOT EXISTS (SELECT 1 FROM sys.database_audit_specifications WHERE name=N''HealthClinicDemoDatabaseSpec'')
CREATE DATABASE AUDIT SPECIFICATION [HealthClinicDemoDatabaseSpec]
    FOR SERVER AUDIT [HealthClinicDemoAudit]
    ADD (SELECT ON OBJECT::dbo.Patients BY [clinic_reader]) WITH (STATE=OFF);');

IF NOT EXISTS (SELECT 1 FROM sys.servers WHERE name=N'HealthClinicDemoLink')
EXEC master.dbo.sp_addlinkedserver @server=N'HealthClinicDemoLink',
    @srvproduct=N'', @provider=N'MSOLEDBSQL', @datasrc=@@SERVERNAME;
IF EXISTS (SELECT 1 FROM sys.linked_logins WHERE server_id=(SELECT server_id FROM sys.servers WHERE name=N'HealthClinicDemoLink') AND local_principal_id=0)
    EXEC master.dbo.sp_droplinkedsrvlogin @rmtsrvname=N'HealthClinicDemoLink', @locallogin=NULL;
IF NOT EXISTS (SELECT 1 FROM sys.linked_logins WHERE server_id=(SELECT server_id FROM sys.servers WHERE name=N'HealthClinicDemoLink') AND local_principal_id=SUSER_ID(N'HealthClinicDemoLogin'))
EXEC master.dbo.sp_addlinkedsrvlogin @rmtsrvname=N'HealthClinicDemoLink',
    @useself=N'True', @locallogin=N'HealthClinicDemoLogin';

DECLARE @Separator nchar(1) = CASE WHEN CHARINDEX(N'/', @BackupDirectory) > 0 THEN N'/' ELSE N'\' END;
DECLARE @BackupFile nvarchar(4000) = @BackupDirectory
    + CASE WHEN RIGHT(@BackupDirectory,1) IN (N'/',N'\') THEN N'' ELSE @Separator END
    + N'HealthClinicDemo.bak';
IF NOT EXISTS (SELECT 1 FROM sys.backup_devices WHERE name=N'HealthClinicDemoBackup')
EXEC master.dbo.sp_addumpdevice @devtype=N'disk',
    @logicalname=N'HealthClinicDemoBackup', @physicalname=@BackupFile;
-- Management: stopped XEvents, private mail profile and optional pending pools.
DECLARE @ResourceGovernor bit = 0;
DECLARE @DatabaseMail bit = CASE WHEN CONVERT(int,SERVERPROPERTY('EngineEdition'))=4 THEN 0 ELSE 1 END;
IF @ResourceGovernor=1 AND CONVERT(int,SERVERPROPERTY('EngineEdition'))<>3
    THROW 51000, 'This Resource Governor recipe requires Enterprise/Developer/Evaluation.', 1;
IF @DatabaseMail=1 AND CONVERT(int,SERVERPROPERTY('EngineEdition'))=4
    THROW 51000, 'Database Mail is unavailable in Express; leave @DatabaseMail=0.', 1;
IF NOT EXISTS (SELECT 1 FROM sys.server_event_sessions WHERE name=N'HealthClinicDemoEvents')
CREATE EVENT SESSION [HealthClinicDemoEvents] ON SERVER
    ADD EVENT sqlserver.error_reported
        (ACTION(sqlserver.database_name) WHERE ([severity]>=(16)))
    ADD TARGET package0.ring_buffer
    WITH (MAX_MEMORY=1024 KB, STARTUP_STATE=OFF);

IF @DatabaseMail=1 AND NOT EXISTS (SELECT 1 FROM msdb.dbo.sysmail_profile WHERE name=N'HealthClinicDemoMail')
    EXEC(N'USE msdb;
CREATE USER [HealthClinicDemoMailUser] FOR LOGIN [HealthClinicDemoLogin];
EXEC dbo.sysmail_add_account_sp @account_name=N''HealthClinicDemoMail'',
    @email_address=N''healthclinic@example.invalid'', @display_name=N''Synthetic fixture'',
    @mailserver_name=N''smtp.example.invalid'', @port=587, @enable_ssl=1;
EXEC dbo.sysmail_add_profile_sp @profile_name=N''HealthClinicDemoMail'',
    @description=N''Private metadata-only OE fixture; no sending.'';
EXEC dbo.sysmail_add_profileaccount_sp @profile_name=N''HealthClinicDemoMail'',
    @account_name=N''HealthClinicDemoMail'', @sequence_number=1;
EXEC dbo.sysmail_add_principalprofile_sp @profile_name=N''HealthClinicDemoMail'',
    @principal_name=N''HealthClinicDemoMailUser'', @is_default=0;');
ELSE IF @DatabaseMail=0
    PRINT N'SKIPPED Database Mail: this edition does not support it.';

IF @ResourceGovernor = 1 AND NOT EXISTS (SELECT 1 FROM sys.resource_governor_resource_pools WHERE name=N'HealthClinicDemoPool')
BEGIN
    EXEC(N'CREATE RESOURCE POOL [HealthClinicDemoPool]
        WITH (MIN_CPU_PERCENT=0, MAX_CPU_PERCENT=10, MIN_MEMORY_PERCENT=0, MAX_MEMORY_PERCENT=10);
    CREATE WORKLOAD GROUP [HealthClinicDemoGroup] USING [HealthClinicDemoPool];
    CREATE EXTERNAL RESOURCE POOL [HealthClinicDemoExternalPool] WITH (MAX_CPU_PERCENT=10);');
    PRINT N'Resource Governor definitions are pending; no server RECONFIGURE was executed.';
END
ELSE
    PRINT N'SKIPPED optional Resource Governor pool/group creation.';
IF CONVERT(int,SERVERPROPERTY('EngineEdition')) IN (2,3)
BEGIN
IF NOT EXISTS (SELECT 1 FROM msdb.dbo.sysjobs WHERE name=N'HealthClinicDemoJob')
BEGIN
IF EXISTS (SELECT 1 FROM msdb.dbo.sysschedules WHERE name=N'HealthClinicDemoSchedule')
    OR EXISTS (SELECT 1 FROM msdb.dbo.sysoperators WHERE name=N'HealthClinicDemoOperator')
    OR EXISTS (SELECT 1 FROM msdb.dbo.sysalerts WHERE name=N'HealthClinicDemoAlert')
    THROW 51000, 'Agent fixture names already exist; nothing was changed.', 1;
EXEC(N'USE ' + @Database + N';
IF OBJECT_ID(N''reporting.usp_RefreshPatientSummary'',N''P'') IS NULL
    THROW 51000, ''Only the installed disposable fixture may be a job target.'', 1;');

DECLARE @JobID uniqueidentifier, @ScheduleID int;
EXEC msdb.dbo.sp_add_operator @name=N'HealthClinicDemoOperator', @enabled=0,
    @email_address=N'healthclinic@example.invalid';
EXEC msdb.dbo.sp_add_job @job_name=N'HealthClinicDemoJob', @enabled=0,
    @description=N'Disabled OE fixture; no workload is started.',
    @notify_level_email=2, @notify_email_operator_name=N'HealthClinicDemoOperator',
    @job_id=@JobID OUTPUT;
EXEC msdb.dbo.sp_add_jobstep @job_id=@JobID, @step_id=1, @step_name=N'Inspect unpaid invoices',
    @subsystem=N'TSQL', @database_name=@DatabaseName,
    @command=N'SELECT InvoiceID, Amount FROM dbo.vw_UnpaidInvoices;',
    @on_success_action=3, @on_fail_action=2;
EXEC msdb.dbo.sp_add_jobstep @job_id=@JobID, @step_id=2, @step_name=N'Inspect totals',
    @subsystem=N'TSQL', @database_name=@DatabaseName,
    @command=N'SELECT * FROM reporting.ufn_InvoiceTotals(NULL);',
    @on_success_action=1, @on_fail_action=2;
EXEC msdb.dbo.sp_add_schedule @schedule_name=N'HealthClinicDemoSchedule', @enabled=0,
    @freq_type=4, @freq_interval=1, @active_start_time=90000,
    @schedule_id=@ScheduleID OUTPUT;
EXEC msdb.dbo.sp_attach_schedule @job_id=@JobID, @schedule_id=@ScheduleID;
EXEC msdb.dbo.sp_add_jobserver @job_id=@JobID, @server_name=N'(LOCAL)';
EXEC msdb.dbo.sp_add_alert @name=N'HealthClinicDemoAlert', @message_id=0, @severity=16,
    @enabled=0, @database_name=@DatabaseName, @job_id=@JobID,
    @delay_between_responses=60;
EXEC msdb.dbo.sp_add_notification @alert_name=N'HealthClinicDemoAlert',
    @operator_name=N'HealthClinicDemoOperator', @notification_method=1;
END;
END
ELSE PRINT N'SKIPPED SQL Server Agent: unsupported on Express.';
/* OPTIONAL EKM: set a REAL signed provider path only when EKM is already enabled. */
DECLARE @ProviderDLL nvarchar(4000)=NULL;
IF @ProviderDLL IS NOT NULL
BEGIN
    IF DB_NAME() <> N'master' OR @ProviderDLL IS NULL
        OR NOT EXISTS (SELECT 1 FROM sys.configurations WHERE name=N'EKM provider enabled' AND value_in_use=1)
        THROW 51000, 'Require master, existing EKM enablement and a signed provider DLL.', 1;
    SET @Sql=N'CREATE CRYPTOGRAPHIC PROVIDER [HealthClinicEKM] FROM FILE=N'''
        + REPLACE(@ProviderDLL,N'''',N'''''') + N''';';
    EXEC(@Sql);
END;
/* OPTIONAL topology: choose snapshot / always-on / replication and provide
   already provisioned prerequisites. No cluster/distributor/replica setup is
   automated; no Agent is started. Snapshot persists until explicitly dropped.
   For replication, provision a disabled Snapshot Agent separately using
   runtime-supplied service credentials; do not embed them in this file. */
DECLARE @Topology varchar(32)=NULL;
IF @Topology IS NOT NULL
BEGIN

DECLARE @Primary sysname=NULL, @Secondary sysname=NULL;
DECLARE @PrimaryEndpoint nvarchar(4000)=NULL, @SecondaryEndpoint nvarchar(4000)=NULL;
DECLARE @Subscriber sysname=NULL, @SubscriberDB sysname=NULL;
DECLARE @CreateListener bit=0, @ListenerName sysname=N'HealthClinicDemoListener';
DECLARE @ListenerIP varchar(45)=NULL, @ListenerSubnet varchar(45)=NULL, @ListenerPort int=1433;

IF DB_NAME() <> N'master' OR IS_SRVROLEMEMBER(N'sysadmin') <> 1
    THROW 51000, 'Run topology recipes in master as sysadmin.', 1;
IF @Topology NOT IN ('snapshot','always-on','replication')
    THROW 51000, 'Select a topology recipe and supply its real prerequisites; no changes made.', 1;
IF DB_ID(@DatabaseName) IS NULL
    THROW 51000, 'The fixture database must already exist.', 1;

EXEC(N'USE ' + @Database + N';
IF OBJECT_ID(N''reporting.usp_RefreshPatientSummary'',N''P'') IS NULL
    THROW 51000, ''Only the installed disposable fixture may be used.'', 1;');

IF @Topology='snapshot'
BEGIN
    DECLARE @SnapshotName sysname=N'HealthClinicDemoSnapshot';
    IF DB_ID(@SnapshotName) IS NOT NULL
        THROW 51000, 'Snapshot name exists; refusing overwrite.', 1;
    DECLARE @Files nvarchar(max)=N'', @Name sysname, @PhysicalName nvarchar(4000);
    DECLARE files CURSOR LOCAL FAST_FORWARD FOR
        SELECT name,physical_name FROM sys.master_files
        WHERE database_id=DB_ID(@DatabaseName) AND type=0 ORDER BY file_id;
    OPEN files;
    FETCH NEXT FROM files INTO @Name,@PhysicalName;
    WHILE @@FETCH_STATUS=0
    BEGIN
        SET @Files += CASE WHEN @Files=N'' THEN N'' ELSE N',' END
            + N'(NAME=N''' + REPLACE(@Name,N'''',N'''''') + N''',FILENAME=N'''
            + REPLACE(@PhysicalName + N'.HealthClinicDemo.ss',N'''',N'''''') + N''')';
        FETCH NEXT FROM files INTO @Name,@PhysicalName;
    END;
    CLOSE files;
    DEALLOCATE files;
    IF @Files=N'' THROW 51000, 'No source data files were found.', 1;
    SET @Sql=N'CREATE DATABASE ' + QUOTENAME(@SnapshotName) + N' ON ' + @Files
        + N' AS SNAPSHOT OF ' + @Database + N';';
    EXEC(@Sql);
END;

IF @Topology='always-on'
BEGIN
    IF @Primary IS NULL OR @Secondary IS NULL
        OR @PrimaryEndpoint IS NULL OR @SecondaryEndpoint IS NULL
        OR ISNULL(CONVERT(int,SERVERPROPERTY('IsHadrEnabled')),0)<>1
        THROW 51000, 'Supply configured HADR replicas/endpoints; HADR must already be enabled.', 1;
    IF EXISTS (SELECT 1 FROM sys.availability_groups WHERE name=N'HealthClinicDemoAG')
        THROW 51000, 'AG name already exists.', 1;
    IF @Primary<>CONVERT(sysname,SERVERPROPERTY('ServerName'))
        THROW 51000, '@Primary must name the connected SQL Server instance.', 1;
    IF NOT EXISTS (SELECT 1 FROM sys.databases
                   WHERE name=@DatabaseName AND recovery_model_desc=N'FULL')
        THROW 51000, 'Use an already FULL-recovery, backed-up and restored fixture database.', 1;
    IF NOT EXISTS (SELECT 1 FROM msdb.dbo.backupset AS b
                   JOIN sys.database_recovery_status AS r ON r.database_guid=b.database_guid
                   WHERE r.database_id=DB_ID(@DatabaseName) AND b.type='D')
        THROW 51000, 'Take a full backup of this exact fixture database before defining its AG.', 1;
    IF @CreateListener=1 AND
        (@ListenerName IS NULL OR LEN(@ListenerName) NOT BETWEEN 1 AND 63
         OR @ListenerIP IS NULL OR @ListenerSubnet IS NULL OR @ListenerPort NOT BETWEEN 1 AND 65535)
        THROW 51000, 'Supply a real listener DNS name, IPv4 address, subnet and port first.', 1;
    SET @Sql=N'CREATE AVAILABILITY GROUP [HealthClinicDemoAG] '
        + CASE WHEN CONVERT(int,SERVERPROPERTY('EngineEdition'))=2 THEN N'WITH (BASIC) ' ELSE N'' END
        + N'FOR DATABASE ' + @Database
        + N' REPLICA ON N''' + REPLACE(@Primary,N'''',N'''''')
        + N''' WITH (ENDPOINT_URL=N''' + REPLACE(@PrimaryEndpoint,N'''',N'''''')
        + N''', AVAILABILITY_MODE=SYNCHRONOUS_COMMIT, FAILOVER_MODE=MANUAL),
        N''' + REPLACE(@Secondary,N'''',N'''''')
        + N''' WITH (ENDPOINT_URL=N''' + REPLACE(@SecondaryEndpoint,N'''',N'''''')
        + N''', AVAILABILITY_MODE=SYNCHRONOUS_COMMIT, FAILOVER_MODE=MANUAL);';
    EXEC(@Sql);
    IF @CreateListener=1
    BEGIN
        SET @Sql=N'ALTER AVAILABILITY GROUP [HealthClinicDemoAG] ADD LISTENER N'''
            + REPLACE(@ListenerName,N'''',N'''''') + N''' (WITH IP ((N'''
            + REPLACE(@ListenerIP,N'''',N'''''') + N''',N'''
            + REPLACE(@ListenerSubnet,N'''',N'''''') + N''')), PORT='
            + CONVERT(nvarchar(10),@ListenerPort) + N');';
        EXEC(@Sql);
    END;
END;

IF @Topology='replication'
BEGIN
    IF @Subscriber IS NULL OR @SubscriberDB IS NULL
        THROW 51000, 'Supply a preconfigured distributor and real subscriber/database.', 1;
    SET @Sql=N'USE ' + @Database + N';
    IF NOT EXISTS (SELECT 1 FROM sys.databases WHERE database_id=DB_ID() AND is_published=1)
        THROW 51000, ''Configure this fixture database for publishing explicitly first.'', 1;
    EXEC sys.sp_addpublication @publication=N''HealthClinicDemoPublication'',
        @description=N''Uninitialized fixture; no Agents are started.'',
        @status=N''active'', @allow_push=N''true'', @allow_pull=N''true'',
        @repl_freq=N''continuous'', @sync_method=N''concurrent'';
    EXEC sys.sp_addarticle @publication=N''HealthClinicDemoPublication'',
        @article=N''Specializations'', @source_owner=N''dbo'',
        @source_object=N''Specializations'', @type=N''logbased'', @pre_creation_cmd=N''none'';
    EXEC sys.sp_addsubscription @publication=N''HealthClinicDemoPublication'',
        @subscriber=N''' + REPLACE(@Subscriber,N'''',N'''''')
        + N''', @destination_db=N''' + REPLACE(@SubscriberDB,N'''',N'''''')
        + N''', @subscription_type=N''push'', @sync_type=N''automatic'', @article=N''all'';';
    EXEC(@Sql);
END;

END;
