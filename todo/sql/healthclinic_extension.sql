/*
    Run after healthclinic_database.sql + healthclinic_domains.sql.
    Keeps the three dbo views; only vw_UnpaidInvoices is indexable without
    changing its results. Its definition only gains SCHEMABINDING.
    Reporting contains an audit log, a materialized patient summary, three
    reporting functions, refresh and appointment-completion procedures.
    No business rows are added by setup.
    Rerunning refreshes derived rows, rather than appending duplicate data.
    Indexed-view writes require the SET options below. No services or
    server configuration are enabled.
*/
SET NOCOUNT ON;
SET XACT_ABORT ON;
SET ANSI_NULLS ON;
SET QUOTED_IDENTIFIER ON;
SET ANSI_PADDING ON;
SET ANSI_WARNINGS ON;
SET ARITHABORT ON;
SET CONCAT_NULL_YIELDS_NULL ON;
SET NUMERIC_ROUNDABORT OFF;
IF DB_NAME() IN (N'master',N'model',N'msdb',N'tempdb')
    OR OBJECT_ID(N'dbo.Appointments',N'U') IS NULL OR TYPE_ID(N'reporting.PatientIDs') IS NULL
    THROW 51000,'Install the canonical database and healthclinic_domains.sql first.',1;
IF @@TRANCOUNT<>0 THROW 51000,'Run without an outer transaction.',1;
IF EXISTS (SELECT 1 FROM sys.triggers WHERE name=N'HealthClinicDatabaseDDL' AND is_disabled=0)
    THROW 51000,'Disable the fixture database DDL trigger before extending its objects.',1;

BEGIN TRY
    BEGIN TRANSACTION;
    IF COL_LENGTH(N'dbo.Doctors',N'SupervisorDoctorID') IS NULL
        ALTER TABLE dbo.Doctors ADD SupervisorDoctorID int NULL;
    IF COL_LENGTH(N'dbo.Doctors',N'PortraitPictureID') IS NULL
        ALTER TABLE dbo.Doctors ADD PortraitPictureID int NULL;
    IF OBJECT_ID(N'dbo.UQ_Doctors_ID_Specialization',N'UQ') IS NULL
        ALTER TABLE dbo.Doctors ADD CONSTRAINT UQ_Doctors_ID_Specialization UNIQUE(DoctorID,SpecializationID);
    IF OBJECT_ID(N'dbo.FK_Doctors_Supervisor',N'F') IS NULL
        EXEC(N'ALTER TABLE dbo.Doctors ADD CONSTRAINT FK_Doctors_Supervisor
            FOREIGN KEY(SupervisorDoctorID,SpecializationID) REFERENCES dbo.Doctors(DoctorID,SpecializationID);');
    IF OBJECT_ID(N'dbo.CK_Doctors_NotOwnSupervisor',N'C') IS NULL
        EXEC(N'ALTER TABLE dbo.Doctors ADD CONSTRAINT CK_Doctors_NotOwnSupervisor CHECK(SupervisorDoctorID<>DoctorID);');
    IF OBJECT_ID(N'dbo.FK_Doctors_Pictures',N'F') IS NULL
        EXEC(N'ALTER TABLE dbo.Doctors ADD CONSTRAINT FK_Doctors_Pictures
            FOREIGN KEY(PortraitPictureID) REFERENCES dbo.Pictures(PictureID);');
    IF COL_LENGTH(N'dbo.Patients',N'RowVersion') IS NULL
        ALTER TABLE dbo.Patients ADD RowVersion rowversion NOT NULL;
    IF OBJECT_ID(N'reporting.AuditLog',N'U') IS NULL
        EXEC(N'CREATE TABLE reporting.AuditLog
        (
            AuditID bigint NOT NULL CONSTRAINT DF_AuditLog_ID DEFAULT(NEXT VALUE FOR reporting.AuditSequence),
            OccurredAt datetime2(3) NOT NULL CONSTRAINT DF_AuditLog_Time DEFAULT SYSUTCDATETIME(),
            UnpaidInvoiceCount bigint NULL,
            ContactPhone reporting.PhoneNumber NULL,
            Payload xml(reporting.EventSchema) NOT NULL,
            CONSTRAINT PK_AuditLog PRIMARY KEY(AuditID,OccurredAt),
            CONSTRAINT CK_AuditLog_Count CHECK(UnpaidInvoiceCount>=0)
        );');
    IF COLUMNPROPERTY(OBJECT_ID(N'reporting.AuditLog'),N'UnpaidInvoiceCount',N'AllowsNull')=0
    BEGIN
        DROP INDEX IF EXISTS NCCI_AuditLog ON reporting.AuditLog;
        IF EXISTS (SELECT 1 FROM sys.stats WHERE object_id=OBJECT_ID(N'reporting.AuditLog') AND name=N'ST_AuditLog_TimeCount')
            DROP STATISTICS reporting.AuditLog.ST_AuditLog_TimeCount;
        ALTER TABLE reporting.AuditLog DROP CONSTRAINT IF EXISTS CK_AuditLog_Count;
        ALTER TABLE reporting.AuditLog ALTER COLUMN UnpaidInvoiceCount bigint NULL;
        ALTER TABLE reporting.AuditLog ADD CONSTRAINT CK_AuditLog_Count CHECK(UnpaidInvoiceCount>=0);
    END;
    IF NOT EXISTS (SELECT 1 FROM sys.indexes WHERE object_id=OBJECT_ID(N'reporting.AuditLog') AND type=6)
        CREATE NONCLUSTERED COLUMNSTORE INDEX NCCI_AuditLog ON reporting.AuditLog(AuditID,OccurredAt,UnpaidInvoiceCount);
    IF NOT EXISTS (SELECT 1 FROM sys.stats WHERE object_id=OBJECT_ID(N'reporting.AuditLog') AND name=N'ST_AuditLog_TimeCount')
        CREATE STATISTICS ST_AuditLog_TimeCount ON reporting.AuditLog(OccurredAt,UnpaidInvoiceCount);
    IF NOT EXISTS (SELECT 1 FROM sys.indexes WHERE object_id=OBJECT_ID(N'reporting.AuditLog') AND name=N'IX_AuditLog_Time')
        CREATE INDEX IX_AuditLog_Time ON reporting.AuditLog(OccurredAt)
            ON HealthClinicAuditTime(OccurredAt);
    IF OBJECT_ID(N'reporting.CurrentInvoices',N'SN') IS NULL
        EXEC(N'CREATE SYNONYM reporting.CurrentInvoices FOR dbo.Invoices;');

    IF OBJECT_ID(N'reporting.PatientSummary',N'U') IS NULL
        EXEC(N'CREATE TABLE reporting.PatientSummary
        (
            PatientID int NOT NULL,
            PatientName nvarchar(201) NOT NULL,
            AppointmentCount bigint NOT NULL,
            LatestAppointmentAt datetime2(7) NULL,
            UpcomingAppointmentCount bigint NOT NULL,
            UnpaidInvoiceCount bigint NOT NULL,
            UnpaidAmount decimal(38,2) NOT NULL,
            PrescriptionCount bigint NOT NULL,
            MaxPrescribingDoctorDepth int NULL,
            RefreshedAt datetime2(3) NOT NULL CONSTRAINT DF_PatientSummary_RefreshedAt DEFAULT SYSUTCDATETIME(),
            CONSTRAINT PK_PatientSummary PRIMARY KEY NONCLUSTERED(PatientID),
            CONSTRAINT CK_PatientSummary_Counts CHECK(AppointmentCount>=0 AND UpcomingAppointmentCount>=0
                AND UnpaidInvoiceCount>=0 AND PrescriptionCount>=0)
        );');
    IF NOT EXISTS (SELECT 1 FROM sys.indexes WHERE object_id=OBJECT_ID(N'reporting.PatientSummary') AND type=5)
        CREATE CLUSTERED COLUMNSTORE INDEX CCI_PatientSummary ON reporting.PatientSummary;
    IF NOT EXISTS (SELECT 1 FROM sys.stats WHERE object_id=OBJECT_ID(N'reporting.PatientSummary') AND name=N'ST_PatientSummary_Unpaid')
        CREATE STATISTICS ST_PatientSummary_Unpaid ON reporting.PatientSummary(UnpaidAmount,UnpaidInvoiceCount);
    IF NOT EXISTS (SELECT 1 FROM sys.indexes WHERE object_id=OBJECT_ID(N'dbo.Appointments') AND type=6)
        CREATE NONCLUSTERED COLUMNSTORE INDEX NCCI_Appointments
            ON dbo.Appointments(AppointmentID,PatientID,DoctorID,ScheduledAt,DurationMinutes,Status);

    DECLARE @Tables TABLE(Name sysname,KeyColumn sysname,DefaultColumn sysname NULL,DefaultExpression nvarchar(100) NULL);
    INSERT @Tables VALUES
        (N'Appointments',N'AppointmentID',NULL,NULL),(N'Doctors',N'DoctorID',NULL,NULL),
        (N'Invoices',N'InvoiceID',N'IsPaid',N'(0)'),(N'LoadGen_Scratch',N'id',NULL,NULL),
        (N'MedicalRecords',N'RecordID',NULL,NULL),(N'Medications',N'MedicationID',N'DosageForm',N'(N''Tablet'')'),
        (N'Patients',N'PatientID',NULL,NULL),(N'Pictures',N'PictureID',NULL,NULL),
        (N'Prescriptions',N'PrescriptionID',NULL,NULL),
        (N'Specializations',N'SpecializationID',N'SpecializationName',N'(N''General Practice'')');
    DECLARE @Name sysname,@Key sysname,@DefaultColumn sysname,@DefaultExpression nvarchar(100),@Sql nvarchar(max);
    DECLARE table_nodes CURSOR LOCAL FAST_FORWARD FOR SELECT Name,KeyColumn,DefaultColumn,DefaultExpression FROM @Tables ORDER BY Name;
    OPEN table_nodes;
    FETCH NEXT FROM table_nodes INTO @Name,@Key,@DefaultColumn,@DefaultExpression;
    WHILE @@FETCH_STATUS=0
    BEGIN
        IF NOT EXISTS (SELECT 1 FROM sys.check_constraints WHERE parent_object_id=OBJECT_ID(N'dbo.'+QUOTENAME(@Name)))
        BEGIN
            SET @Sql=N'ALTER TABLE dbo.'+QUOTENAME(@Name)+N' ADD CONSTRAINT '+QUOTENAME(N'CK_HealthClinic_'+@Name)
                +N' CHECK('+QUOTENAME(@Key)+N'>0);';
            EXEC(@Sql);
        END;
        IF @DefaultColumn IS NOT NULL AND NOT EXISTS
            (SELECT 1 FROM sys.default_constraints WHERE parent_object_id=OBJECT_ID(N'dbo.'+QUOTENAME(@Name)))
        BEGIN
            SET @Sql=N'ALTER TABLE dbo.'+QUOTENAME(@Name)+N' ADD CONSTRAINT '+QUOTENAME(N'DF_HealthClinic_'+@Name)
                +N' DEFAULT '+@DefaultExpression+N' FOR '+QUOTENAME(@DefaultColumn)+N';';
            EXEC(@Sql);
        END;
        FETCH NEXT FROM table_nodes INTO @Name,@Key,@DefaultColumn,@DefaultExpression;
    END;
    CLOSE table_nodes;
    DEALLOCATE table_nodes;
    IF NOT EXISTS (SELECT 1 FROM sys.stats WHERE object_id=OBJECT_ID(N'dbo.Appointments') AND name=N'ST_Appointments_StatusDate')
        CREATE STATISTICS ST_Appointments_StatusDate ON dbo.Appointments(Status,ScheduledAt);
    IF NOT EXISTS (SELECT 1 FROM sys.indexes WHERE object_id=OBJECT_ID(N'dbo.Invoices') AND name=N'IX_Invoices_Unpaid')
        CREATE INDEX IX_Invoices_Unpaid ON dbo.Invoices(InvoiceDate DESC) INCLUDE(AppointmentID,Amount) WHERE IsPaid=0;
    IF OBJECTPROPERTYEX(OBJECT_ID(N'dbo.vw_UnpaidInvoices'),N'IsSchemaBound')=0
        EXEC(N'ALTER VIEW dbo.vw_UnpaidInvoices WITH SCHEMABINDING AS
            SELECT i.InvoiceID,i.InvoiceDate,i.Amount,
                p.FirstName+'' ''+p.LastName AS PatientName,p.Phone AS PatientPhone,
                a.ScheduledAt AS AppointmentDate
            FROM dbo.Invoices i
            JOIN dbo.Appointments a ON a.AppointmentID=i.AppointmentID
            JOIN dbo.Patients p ON p.PatientID=a.PatientID
            WHERE i.IsPaid=0;');
    IF NOT EXISTS (SELECT 1 FROM sys.indexes WHERE object_id=OBJECT_ID(N'dbo.vw_UnpaidInvoices') AND type=1)
        CREATE UNIQUE CLUSTERED INDEX CIX_UnpaidInvoices ON dbo.vw_UnpaidInvoices(InvoiceID);
    IF NOT EXISTS (SELECT 1 FROM sys.indexes WHERE object_id=OBJECT_ID(N'dbo.vw_UnpaidInvoices') AND name=N'IX_UnpaidInvoices_AppointmentDate')
        CREATE INDEX IX_UnpaidInvoices_AppointmentDate ON dbo.vw_UnpaidInvoices(AppointmentDate) INCLUDE(Amount,PatientName);
    IF NOT EXISTS (SELECT 1 FROM sys.stats WHERE object_id=OBJECT_ID(N'dbo.vw_UnpaidInvoices') AND name=N'ST_UnpaidInvoices_Amount')
        CREATE STATISTICS ST_UnpaidInvoices_Amount ON dbo.vw_UnpaidInvoices(Amount);
    COMMIT TRANSACTION;
END TRY
BEGIN CATCH
    IF XACT_STATE()<>0 ROLLBACK TRANSACTION;
    THROW;
END CATCH;
GO

SET NOCOUNT ON;
SET XACT_ABORT ON;
SET ANSI_NULLS ON;
SET QUOTED_IDENTIFIER ON;
SET ANSI_PADDING ON;
SET ANSI_WARNINGS ON;
SET ARITHABORT ON;
SET CONCAT_NULL_YIELDS_NULL ON;
SET NUMERIC_ROUNDABORT OFF;
IF ISNULL(OBJECTPROPERTYEX(OBJECT_ID(N'dbo.vw_UnpaidInvoices'),N'IsIndexed'),0)<>1
    OR OBJECT_ID(N'reporting.PatientSummary',N'U') IS NULL
    OR ISNULL(COLUMNPROPERTY(OBJECT_ID(N'reporting.AuditLog'),N'UnpaidInvoiceCount',N'AllowsNull'),0)<>1
    THROW 51000,'Install the reporting tables and existing-view indexes first.',1;
BEGIN TRY
    BEGIN TRANSACTION;
    EXEC(N'CREATE OR ALTER FUNCTION reporting.ufn_DoctorDepth(@DoctorID int,@Remaining int)
    RETURNS int AS
    BEGIN
        IF @Remaining IS NULL OR @Remaining<0 RETURN -1;
        DECLARE @Supervisor int;
        SELECT @Supervisor=SupervisorDoctorID FROM dbo.Doctors WHERE DoctorID=@DoctorID;
        IF @Supervisor IS NULL RETURN 0;
        DECLARE @Depth int=reporting.ufn_DoctorDepth(@Supervisor,@Remaining-1);
        RETURN CASE WHEN @Depth<0 THEN -1 ELSE @Depth+1 END;
    END;');
    EXEC(N'CREATE OR ALTER FUNCTION reporting.ufn_PatientPrescriptions(@PatientID int)
    RETURNS TABLE AS RETURN
        SELECT a.PatientID,r.RecordID,p.PrescriptionID,m.MedicationName,
            p.Dosage,p.FrequencyPerDay,p.DurationDays,
            d.FirstName+N'' ''+d.LastName AS DoctorName,
            pic.ContentType AS PortraitContentType,
            reporting.ufn_DoctorDepth(d.DoctorID,16) AS SupervisorDepth
        FROM dbo.Appointments a
        JOIN dbo.MedicalRecords r ON r.AppointmentID=a.AppointmentID
        JOIN dbo.Prescriptions p ON p.RecordID=r.RecordID
        JOIN dbo.Medications m ON m.MedicationID=p.MedicationID
        JOIN dbo.Doctors d ON d.DoctorID=a.DoctorID
        LEFT JOIN dbo.Pictures pic ON pic.PictureID=d.PortraitPictureID
        WHERE @PatientID IS NULL OR a.PatientID=@PatientID;');
    EXEC(N'CREATE OR ALTER FUNCTION reporting.ufn_InvoiceTotals(@PatientID int)
    RETURNS @Totals TABLE(PatientID int,InvoiceCount bigint,TotalAmount decimal(38,2))
    AS
    BEGIN
        INSERT @Totals
        SELECT a.PatientID,COUNT_BIG(*),SUM(v.Amount)
        FROM dbo.vw_UnpaidInvoices v WITH (NOEXPAND)
        JOIN reporting.CurrentInvoices i ON i.InvoiceID=v.InvoiceID
        JOIN dbo.Appointments a ON a.AppointmentID=i.AppointmentID
        WHERE @PatientID IS NULL OR a.PatientID=@PatientID
        GROUP BY a.PatientID;
        RETURN;
    END;');
    EXEC(N'CREATE OR ALTER PROCEDURE reporting.usp_RefreshPatientSummary AS
    BEGIN
        SET NOCOUNT ON;
        SET XACT_ABORT ON;
        DECLARE @RefreshedAt datetime2(3)=SYSUTCDATETIME(),@Patients bigint;
        BEGIN TRY
            BEGIN TRANSACTION;
            DELETE FROM reporting.PatientSummary;
            WITH History AS
            (
                SELECT PatientID,COUNT_BIG(DISTINCT AppointmentID) AS AppointmentCount,
                    MAX(ScheduledAt) AS LatestAppointmentAt
                FROM dbo.vw_PatientHistory GROUP BY PatientID
            ), Upcoming AS
            (
                SELECT a.PatientID,COUNT_BIG(*) AS AppointmentCount
                FROM dbo.vw_UpcomingAppointments v
                JOIN dbo.Appointments a ON a.AppointmentID=v.AppointmentID
                GROUP BY a.PatientID
            ), Prescriptions AS
            (
                SELECT PatientID,COUNT_BIG(*) AS PrescriptionCount,
                    MAX(SupervisorDepth) AS MaxDoctorDepth
                FROM reporting.ufn_PatientPrescriptions(NULL) GROUP BY PatientID
            )
            INSERT reporting.PatientSummary
                (PatientID,PatientName,AppointmentCount,LatestAppointmentAt,UpcomingAppointmentCount,
                 UnpaidInvoiceCount,UnpaidAmount,PrescriptionCount,MaxPrescribingDoctorDepth,RefreshedAt)
            SELECT p.PatientID,p.FirstName+N'' ''+p.LastName,ISNULL(h.AppointmentCount,0),h.LatestAppointmentAt,
                ISNULL(u.AppointmentCount,0),ISNULL(i.InvoiceCount,0),ISNULL(i.TotalAmount,0),
                ISNULL(r.PrescriptionCount,0),r.MaxDoctorDepth,@RefreshedAt
            FROM dbo.Patients p
            LEFT JOIN History h ON h.PatientID=p.PatientID
            LEFT JOIN Upcoming u ON u.PatientID=p.PatientID
            LEFT JOIN reporting.ufn_InvoiceTotals(NULL) i ON i.PatientID=p.PatientID
            LEFT JOIN Prescriptions r ON r.PatientID=p.PatientID;
            SET @Patients=ROWCOUNT_BIG();
            COMMIT TRANSACTION;
            SELECT @Patients AS PatientCount,@RefreshedAt AS RefreshedAt;
        END TRY
        BEGIN CATCH
            IF XACT_STATE()<>0 ROLLBACK TRANSACTION;
            THROW;
        END CATCH;
    END;');
    EXEC(N'CREATE OR ALTER PROCEDURE reporting.usp_CompleteAppointment
        @AppointmentID int,@Diagnosis nvarchar(500)=NULL,
        @Treatment nvarchar(max)=NULL,@Notes nvarchar(max)=NULL,
        @NewRecordID int OUTPUT
    AS
    BEGIN
        SET NOCOUNT ON;
        SET XACT_ABORT ON;
        BEGIN TRY
            BEGIN TRANSACTION;
            EXEC dbo.usp_AddMedicalRecord @AppointmentID=@AppointmentID,
                @Diagnosis=@Diagnosis,@Treatment=@Treatment,@Notes=@Notes,
                @NewRecordID=@NewRecordID OUTPUT;
            EXEC reporting.usp_RefreshPatientSummary;
            COMMIT TRANSACTION;
        END TRY
        BEGIN CATCH
            IF XACT_STATE()<>0 ROLLBACK TRANSACTION;
            THROW;
        END CATCH;
    END;');
    EXEC(N'CREATE OR ALTER PROCEDURE reporting.usp_LogClinicEvent
        @Payload xml,@PatientIDs reporting.PatientIDs READONLY,@AuditID bigint=NULL OUTPUT
    AS
    BEGIN
        SET NOCOUNT ON;
        SET @AuditID=NEXT VALUE FOR reporting.AuditSequence;
        -- Unscoped table events do not scan invoices; NULL means not requested.
        DECLARE @Count bigint;
        IF EXISTS(SELECT 1 FROM @PatientIDs)
            SELECT @Count=ISNULL(SUM(t.InvoiceCount),0)
            FROM @PatientIDs p CROSS APPLY reporting.ufn_InvoiceTotals(p.PatientID) t;
        INSERT reporting.AuditLog(AuditID,UnpaidInvoiceCount,Payload) VALUES(@AuditID,@Count,@Payload);
    END;');
    EXEC(N'CREATE OR ALTER TRIGGER reporting.trg_AuditLog_AppendOnly ON reporting.AuditLog
        AFTER UPDATE,DELETE AS
        BEGIN
            IF ROWCOUNT_BIG()=0 RETURN;
            THROW 51000,''The audit log is append-only.'',1;
        END;');
    EXEC(N'CREATE OR ALTER TRIGGER dbo.trg_UnpaidInvoicesDelete ON dbo.vw_UnpaidInvoices
        INSTEAD OF DELETE AS
        BEGIN
            SET NOCOUNT ON;
            DELETE i FROM dbo.Invoices i JOIN deleted d ON d.InvoiceID=i.InvoiceID;
        END;');
    DECLARE @Name sysname,@Trigger sysname,@Sql nvarchar(max);
    DECLARE tables_audit CURSOR LOCAL FAST_FORWARD FOR
        SELECT name FROM sys.tables WHERE schema_id=SCHEMA_ID(N'dbo') AND name IN
            (N'Appointments',N'Doctors',N'Invoices',N'LoadGen_Scratch',N'MedicalRecords',
             N'Medications',N'Patients',N'Pictures',N'Prescriptions',N'Specializations');
    OPEN tables_audit;
    FETCH NEXT FROM tables_audit INTO @Name;
    WHILE @@FETCH_STATUS=0
    BEGIN
        SET @Trigger=CASE WHEN @Name=N'Appointments' THEN N'trg_AppointmentsAudit' ELSE N'trg_HealthClinic_'+@Name END;
        SET @Sql=N'CREATE OR ALTER TRIGGER dbo.'+QUOTENAME(@Trigger)+N' ON dbo.'+QUOTENAME(@Name)+N'
        AFTER INSERT,UPDATE,DELETE AS
        BEGIN
            IF ROWCOUNT_BIG()=0 RETURN;
            SET NOCOUNT ON;
            DECLARE @Payload xml=(SELECT N'''+REPLACE(@Name,N'''',N'''''')+N''' AS source,
                (SELECT COUNT_BIG(*) FROM inserted) AS inserted,
                (SELECT COUNT_BIG(*) FROM deleted) AS deleted FOR XML PATH(''event''),TYPE);
            EXEC reporting.usp_LogClinicEvent @Payload=@Payload;
        END;';
        EXEC(@Sql);
        FETCH NEXT FROM tables_audit INTO @Name;
    END;
    CLOSE tables_audit;
    DEALLOCATE tables_audit;
    DECLARE views_guard CURSOR LOCAL FAST_FORWARD FOR SELECT name FROM sys.views
        WHERE schema_id=SCHEMA_ID(N'dbo') AND name IN(N'vw_PatientHistory',N'vw_UpcomingAppointments');
    OPEN views_guard;
    FETCH NEXT FROM views_guard INTO @Name;
    WHILE @@FETCH_STATUS=0
    BEGIN
        SET @Sql=N'CREATE OR ALTER TRIGGER dbo.'+QUOTENAME(N'trg_HealthClinic_'+@Name)+N' ON dbo.'+QUOTENAME(@Name)+N'
            INSTEAD OF DELETE AS THROW 51000,''Delete through the base tables, not a joined reporting view.'',1;';
        EXEC(@Sql);
        FETCH NEXT FROM views_guard INTO @Name;
    END;
    CLOSE views_guard;
    DEALLOCATE views_guard;
    EXEC(N'CREATE OR ALTER TRIGGER HealthClinicDatabaseDDL ON DATABASE FOR DDL_TABLE_EVENTS AS
        BEGIN
            SET NOCOUNT ON;
            DECLARE @Payload xml=(SELECT EVENTDATA() AS details FOR XML PATH(''event''),TYPE);
            EXEC reporting.usp_LogClinicEvent @Payload=@Payload;
        END;');
    DISABLE TRIGGER HealthClinicDatabaseDDL ON DATABASE;
    DECLARE owners CURSOR LOCAL FAST_FORWARD FOR SELECT name FROM sys.objects
        WHERE schema_id=SCHEMA_ID(N'reporting') AND parent_object_id=0
          AND name IN(N'AuditLog',N'PatientSummary',N'CurrentInvoices',N'AuditSequence',
              N'ufn_DoctorDepth',N'ufn_PatientPrescriptions',N'ufn_InvoiceTotals',
              N'usp_CompleteAppointment',N'usp_LogClinicEvent',N'usp_RefreshPatientSummary')
          AND ISNULL(principal_id,0)<>1;
    OPEN owners;
    FETCH NEXT FROM owners INTO @Name;
    WHILE @@FETCH_STATUS=0
    BEGIN
        SET @Sql=N'ALTER AUTHORIZATION ON OBJECT::reporting.'+QUOTENAME(@Name)+N' TO dbo;';
        EXEC(@Sql);
        FETCH NEXT FROM owners INTO @Name;
    END;
    CLOSE owners;
    DEALLOCATE owners;
    COMMIT TRANSACTION;
END TRY
BEGIN CATCH
    IF XACT_STATE()<>0 ROLLBACK TRANSACTION;
    THROW;
END CATCH;
EXEC reporting.usp_RefreshPatientSummary;
