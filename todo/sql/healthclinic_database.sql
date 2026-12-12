USE [HealthClinic];
GO
-- Not scripted: data, server-level objects, system objects, CLR assemblies,
-- full-text and Service Broker objects, external objects, credentials,
-- certificates and keys, and dependencies across databases.
/* Table: [dbo].[Appointments]  Database: HealthClinic */
SET ANSI_PADDING ON;
GO

IF OBJECT_ID(N'[dbo].[Appointments]', N'U') IS NULL
CREATE TABLE [dbo].[Appointments] (
    [AppointmentID] int IDENTITY(1,1) NOT NULL,
    [PatientID] int NOT NULL,
    [DoctorID] int NOT NULL,
    [ScheduledAt] datetime2(7) NOT NULL,
    [DurationMinutes] int NOT NULL CONSTRAINT [DF__Appointme__Durat__5535A963] DEFAULT ((30)),
    [Status] nvarchar(30) NOT NULL CONSTRAINT [DF__Appointme__Statu__5629CD9C] DEFAULT ('Scheduled'),
    [Reason] nvarchar(500) NULL,
    CONSTRAINT [PK_Appointments] PRIMARY KEY CLUSTERED ([AppointmentID] ASC)
);
GO

IF NOT EXISTS (SELECT 1 FROM sys.indexes WHERE name = N'IX_Appointments_PatientID' AND object_id = OBJECT_ID(N'[dbo].[Appointments]'))
CREATE NONCLUSTERED INDEX [IX_Appointments_PatientID]
    ON [dbo].[Appointments] ([PatientID] ASC);
GO

IF NOT EXISTS (SELECT 1 FROM sys.indexes WHERE name = N'IX_Appointments_DoctorID' AND object_id = OBJECT_ID(N'[dbo].[Appointments]'))
CREATE NONCLUSTERED INDEX [IX_Appointments_DoctorID]
    ON [dbo].[Appointments] ([DoctorID] ASC);
GO

IF NOT EXISTS (SELECT 1 FROM sys.indexes WHERE name = N'IX_Appointments_ScheduledAt' AND object_id = OBJECT_ID(N'[dbo].[Appointments]'))
CREATE NONCLUSTERED INDEX [IX_Appointments_ScheduledAt]
    ON [dbo].[Appointments] ([ScheduledAt] ASC);
GO

/* Table: [dbo].[Doctors]  Database: HealthClinic */
SET ANSI_PADDING ON;
GO

IF OBJECT_ID(N'[dbo].[Doctors]', N'U') IS NULL
CREATE TABLE [dbo].[Doctors] (
    [DoctorID] int IDENTITY(1,1) NOT NULL,
    [SpecializationID] int NOT NULL,
    [FirstName] nvarchar(100) NOT NULL,
    [LastName] nvarchar(100) NOT NULL,
    [Email] nvarchar(200) NOT NULL,
    [Phone] nvarchar(30) NULL,
    [LicenseNumber] nvarchar(50) NOT NULL,
    [IsAvailable] bit NOT NULL CONSTRAINT [DF__Doctors__IsAvail__4E88ABD4] DEFAULT ((1)),
    CONSTRAINT [PK_Doctors] PRIMARY KEY CLUSTERED ([DoctorID] ASC)
);
GO

IF NOT EXISTS (SELECT 1 FROM sys.objects WHERE name = N'UQ_Doctors_LicenseNumber' AND parent_object_id = OBJECT_ID(N'[dbo].[Doctors]'))
ALTER TABLE [dbo].[Doctors]
    ADD CONSTRAINT [UQ_Doctors_LicenseNumber] UNIQUE NONCLUSTERED ([LicenseNumber] ASC);
GO

IF NOT EXISTS (SELECT 1 FROM sys.objects WHERE name = N'UQ_Doctors_Email' AND parent_object_id = OBJECT_ID(N'[dbo].[Doctors]'))
ALTER TABLE [dbo].[Doctors]
    ADD CONSTRAINT [UQ_Doctors_Email] UNIQUE NONCLUSTERED ([Email] ASC);
GO

IF NOT EXISTS (SELECT 1 FROM sys.indexes WHERE name = N'IX_Doctors_SpecializationID' AND object_id = OBJECT_ID(N'[dbo].[Doctors]'))
CREATE NONCLUSTERED INDEX [IX_Doctors_SpecializationID]
    ON [dbo].[Doctors] ([SpecializationID] ASC);
GO

/* Table: [dbo].[Invoices]  Database: HealthClinic */
SET ANSI_PADDING ON;
GO

IF OBJECT_ID(N'[dbo].[Invoices]', N'U') IS NULL
CREATE TABLE [dbo].[Invoices] (
    [InvoiceID] int IDENTITY(1,1) NOT NULL,
    [AppointmentID] int NOT NULL,
    [InvoiceDate] datetime2(7) NOT NULL,
    [Amount] decimal(10,2) NOT NULL,
    [IsPaid] bit NOT NULL,
    [PaidAt] datetime2(7) NULL,
    CONSTRAINT [PK_Invoices] PRIMARY KEY CLUSTERED ([InvoiceID] ASC)
);
GO

/* Table: [dbo].[LoadGen_Scratch]  Database: HealthClinic */
SET ANSI_PADDING ON;
GO

IF OBJECT_ID(N'[dbo].[LoadGen_Scratch]', N'U') IS NULL
CREATE TABLE [dbo].[LoadGen_Scratch] (
    [id] bigint IDENTITY(1,1) NOT NULL,
    [grp] int NOT NULL,
    [val] int NOT NULL,
    [payload] char(400) NOT NULL CONSTRAINT [DF_LoadGen_payload] DEFAULT (replicate('x',(400))),
    [ts] datetime2(3) NOT NULL CONSTRAINT [DF_LoadGen_ts] DEFAULT (sysdatetime()),
    CONSTRAINT [PK_LoadGen_Scratch] PRIMARY KEY CLUSTERED ([id] ASC)
);
GO

IF NOT EXISTS (SELECT 1 FROM sys.indexes WHERE name = N'IX_LoadGen_Scratch_grp' AND object_id = OBJECT_ID(N'[dbo].[LoadGen_Scratch]'))
CREATE NONCLUSTERED INDEX [IX_LoadGen_Scratch_grp]
    ON [dbo].[LoadGen_Scratch] ([grp] ASC)
    INCLUDE ([val]);
GO

/* Table: [dbo].[MedicalRecords]  Database: HealthClinic */
SET ANSI_PADDING ON;
GO

IF OBJECT_ID(N'[dbo].[MedicalRecords]', N'U') IS NULL
CREATE TABLE [dbo].[MedicalRecords] (
    [RecordID] int IDENTITY(1,1) NOT NULL,
    [AppointmentID] int NOT NULL,
    [Diagnosis] nvarchar(500) NULL,
    [Treatment] nvarchar(MAX) NULL,
    [Notes] nvarchar(MAX) NULL,
    [CreatedAt] datetime2(7) NOT NULL CONSTRAINT [DF__MedicalRe__Creat__5AEE82B9] DEFAULT (sysdatetime()),
    CONSTRAINT [PK_MedicalRecords] PRIMARY KEY CLUSTERED ([RecordID] ASC)
);
GO

/* Table: [dbo].[Medications]  Database: HealthClinic */
SET ANSI_PADDING ON;
GO

IF OBJECT_ID(N'[dbo].[Medications]', N'U') IS NULL
CREATE TABLE [dbo].[Medications] (
    [MedicationID] int IDENTITY(1,1) NOT NULL,
    [MedicationName] nvarchar(200) NOT NULL,
    [GenericName] nvarchar(200) NULL,
    [DosageForm] nvarchar(80) NULL,
    [Strength] nvarchar(50) NULL,
    CONSTRAINT [PK_Medications] PRIMARY KEY CLUSTERED ([MedicationID] ASC)
);
GO

/* Table: [dbo].[Patients]  Database: HealthClinic */
SET ANSI_PADDING ON;
GO

IF OBJECT_ID(N'[dbo].[Patients]', N'U') IS NULL
CREATE TABLE [dbo].[Patients] (
    [PatientID] int IDENTITY(1,1) NOT NULL,
    [FirstName] nvarchar(100) NOT NULL,
    [LastName] nvarchar(100) NOT NULL,
    [DateOfBirth] date NOT NULL,
    [Gender] char(1) NULL,
    [Email] nvarchar(200) NULL,
    [Phone] nvarchar(30) NULL,
    [Address] nvarchar(300) NULL,
    [RegisteredAt] datetime2(7) NOT NULL CONSTRAINT [DF__Patients__Regist__52593CB8] DEFAULT (sysdatetime()),
    CONSTRAINT [PK_Patients] PRIMARY KEY CLUSTERED ([PatientID] ASC) WITH (FILLFACTOR = 100)
);
GO

IF NOT EXISTS (SELECT 1 FROM sys.indexes WHERE name = N'IX_Patients_LastName' AND object_id = OBJECT_ID(N'[dbo].[Patients]'))
CREATE NONCLUSTERED INDEX [IX_Patients_LastName]
    ON [dbo].[Patients] ([LastName] ASC, [FirstName] ASC);
GO

/* Table: [dbo].[Pictures]  Database: HealthClinic */
SET ANSI_PADDING ON;
GO

IF OBJECT_ID(N'[dbo].[Pictures]', N'U') IS NULL
CREATE TABLE [dbo].[Pictures] (
    [PictureID] int IDENTITY(1,1) NOT NULL,
    [Name] nvarchar(200) NOT NULL,
    [FileName] nvarchar(260) NULL,
    [ContentType] varchar(100) NOT NULL,
    [Description] nvarchar(400) NULL,
    [Data] varbinary(MAX) NOT NULL,
    [SizeBytes] AS (datalength([Data])),
    [CreatedAt] datetime2(0) NOT NULL CONSTRAINT [DF_Pictures_CreatedAt] DEFAULT (sysutcdatetime()),
    CONSTRAINT [PK_Pictures] PRIMARY KEY CLUSTERED ([PictureID] ASC)
);
GO

IF NOT EXISTS (SELECT 1 FROM sys.objects WHERE name = N'UQ_Pictures_Name' AND parent_object_id = OBJECT_ID(N'[dbo].[Pictures]'))
ALTER TABLE [dbo].[Pictures]
    ADD CONSTRAINT [UQ_Pictures_Name] UNIQUE NONCLUSTERED ([Name] ASC);
GO

/* Table: [dbo].[Prescriptions]  Database: HealthClinic */
SET ANSI_PADDING ON;
GO

IF OBJECT_ID(N'[dbo].[Prescriptions]', N'U') IS NULL
CREATE TABLE [dbo].[Prescriptions] (
    [PrescriptionID] int IDENTITY(1,1) NOT NULL,
    [RecordID] int NOT NULL,
    [MedicationID] int NOT NULL,
    [Dosage] nvarchar(100) NOT NULL,
    [FrequencyPerDay] tinyint NOT NULL CONSTRAINT [DF__Prescript__Frequ__60A75C0F] DEFAULT ((1)),
    [DurationDays] int NOT NULL CONSTRAINT [DF__Prescript__Durat__619B8048] DEFAULT ((7)),
    [Instructions] nvarchar(300) NULL,
    CONSTRAINT [PK_Prescriptions] PRIMARY KEY CLUSTERED ([PrescriptionID] ASC)
);
GO

IF NOT EXISTS (SELECT 1 FROM sys.indexes WHERE name = N'IX_Prescriptions_RecordID' AND object_id = OBJECT_ID(N'[dbo].[Prescriptions]'))
CREATE NONCLUSTERED INDEX [IX_Prescriptions_RecordID]
    ON [dbo].[Prescriptions] ([RecordID] ASC);
GO

/* Table: [dbo].[Specializations]  Database: HealthClinic */
SET ANSI_PADDING ON;
GO

IF OBJECT_ID(N'[dbo].[Specializations]', N'U') IS NULL
CREATE TABLE [dbo].[Specializations] (
    [SpecializationID] int IDENTITY(1,1) NOT NULL,
    [SpecializationName] nvarchar(150) NOT NULL,
    CONSTRAINT [PK_Specializations] PRIMARY KEY CLUSTERED ([SpecializationID] ASC)
);
GO

SET ANSI_NULLS ON;
GO
SET QUOTED_IDENTIFIER ON;
GO

CREATE   VIEW dbo.vw_PatientHistory
AS
    SELECT
        pt.PatientID,
        pt.FirstName + ' ' + pt.LastName   AS PatientName,
        a.AppointmentID,
        a.ScheduledAt,
        d.FirstName + ' ' + d.LastName     AS DoctorName,
        s.SpecializationName,
        mr.Diagnosis,
        mr.Treatment
    FROM dbo.Patients        pt
    JOIN dbo.Appointments    a  ON a.PatientID       = pt.PatientID
    JOIN dbo.Doctors         d  ON d.DoctorID        = a.DoctorID
    JOIN dbo.Specializations s  ON s.SpecializationID = d.SpecializationID
    LEFT JOIN dbo.MedicalRecords mr ON mr.AppointmentID = a.AppointmentID;

GO
SET ANSI_NULLS ON;
GO
SET QUOTED_IDENTIFIER ON;
GO

CREATE   VIEW dbo.vw_UnpaidInvoices
AS
    SELECT
        i.InvoiceID,
        i.InvoiceDate,
        i.Amount,
        p.FirstName + ' ' + p.LastName AS PatientName,
        p.Phone                        AS PatientPhone,
        a.ScheduledAt                  AS AppointmentDate
    FROM dbo.Invoices       i
    JOIN dbo.Appointments   a ON a.AppointmentID = i.AppointmentID
    JOIN dbo.Patients       p ON p.PatientID     = a.PatientID
    WHERE i.IsPaid = 0;

GO
SET ANSI_NULLS ON;
GO
SET QUOTED_IDENTIFIER ON;
GO

-- ---- Views ----

CREATE   VIEW dbo.vw_UpcomingAppointments
AS
    SELECT
        a.AppointmentID,
        a.ScheduledAt,
        a.DurationMinutes,
        a.Status,
        p.FirstName + ' ' + p.LastName AS PatientName,
        p.Phone                        AS PatientPhone,
        d.FirstName + ' ' + d.LastName AS DoctorName,
        s.SpecializationName
    FROM dbo.Appointments    a
    JOIN dbo.Patients        p ON p.PatientID = a.PatientID
    JOIN dbo.Doctors         d ON d.DoctorID  = a.DoctorID
    JOIN dbo.Specializations s ON s.SpecializationID = d.SpecializationID
    WHERE a.ScheduledAt >= SYSDATETIME()
      AND a.Status = 'Scheduled';

GO
SET ANSI_NULLS ON;
GO
SET QUOTED_IDENTIFIER ON;
GO

CREATE   PROCEDURE dbo.usp_AddMedicalRecord
    @AppointmentID INT,
    @Diagnosis     NVARCHAR(500) = NULL,
    @Treatment     NVARCHAR(MAX) = NULL,
    @Notes         NVARCHAR(MAX) = NULL,
    @NewRecordID   INT           OUTPUT
AS
BEGIN
    SET NOCOUNT ON;
    INSERT INTO dbo.MedicalRecords (AppointmentID, Diagnosis, Treatment, Notes)
    VALUES (@AppointmentID, @Diagnosis, @Treatment, @Notes);
    SET @NewRecordID = SCOPE_IDENTITY();

    -- Mark appointment as Completed
    UPDATE dbo.Appointments
    SET    Status = 'Completed'
    WHERE  AppointmentID = @AppointmentID;
END;

GO
SET ANSI_NULLS ON;
GO
SET QUOTED_IDENTIFIER ON;
GO

-- ---- Stored Procedures ----

CREATE   PROCEDURE dbo.usp_BookAppointment
    @PatientID       INT,
    @DoctorID        INT,
    @ScheduledAt     DATETIME2,
    @DurationMinutes INT           = 30,
    @Reason          NVARCHAR(500) = NULL,
    @NewAppointmentID INT          OUTPUT
AS
BEGIN
    SET NOCOUNT ON;
    -- Check for overlapping appointment for the same doctor
    IF EXISTS (
        SELECT 1 FROM dbo.Appointments
        WHERE  DoctorID   = @DoctorID
          AND  Status     = 'Scheduled'
          AND  ScheduledAt < DATEADD(MINUTE, @DurationMinutes, @ScheduledAt)
          AND  DATEADD(MINUTE, DurationMinutes, ScheduledAt) > @ScheduledAt
    )
    BEGIN
        RAISERROR('The doctor already has an overlapping appointment at that time.', 16, 1);
        RETURN;
    END

    INSERT INTO dbo.Appointments (PatientID, DoctorID, ScheduledAt, DurationMinutes, Status, Reason)
    VALUES (@PatientID, @DoctorID, @ScheduledAt, @DurationMinutes, 'Scheduled', @Reason);
    SET @NewAppointmentID = SCOPE_IDENTITY();
END;

GO
SET ANSI_NULLS ON;
GO
SET QUOTED_IDENTIFIER ON;
GO

CREATE   PROCEDURE dbo.usp_GetDoctorSchedule
    @DoctorID  INT,
    @FromDate  DATE = NULL,
    @ToDate    DATE = NULL
AS
BEGIN
    SET NOCOUNT ON;
    SELECT
        a.AppointmentID,
        a.ScheduledAt,
        a.DurationMinutes,
        a.Status,
        p.FirstName + ' ' + p.LastName AS PatientName,
        a.Reason
    FROM dbo.Appointments a
    JOIN dbo.Patients     p ON p.PatientID = a.PatientID
    WHERE a.DoctorID = @DoctorID
      AND (@FromDate IS NULL OR CAST(a.ScheduledAt AS DATE) >= @FromDate)
      AND (@ToDate   IS NULL OR CAST(a.ScheduledAt AS DATE) <= @ToDate)
    ORDER BY a.ScheduledAt;
END;

GO
IF NOT EXISTS (SELECT 1 FROM sys.objects WHERE name = N'FK_Appointments_Doctors' AND parent_object_id = OBJECT_ID(N'[dbo].[Appointments]'))
ALTER TABLE [dbo].[Appointments] WITH CHECK
    ADD CONSTRAINT [FK_Appointments_Doctors]
    FOREIGN KEY ([DoctorID])
    REFERENCES [dbo].[Doctors] ([DoctorID]);
GO

IF NOT EXISTS (SELECT 1 FROM sys.objects WHERE name = N'FK_Appointments_Patients' AND parent_object_id = OBJECT_ID(N'[dbo].[Appointments]'))
ALTER TABLE [dbo].[Appointments] WITH CHECK
    ADD CONSTRAINT [FK_Appointments_Patients]
    FOREIGN KEY ([PatientID])
    REFERENCES [dbo].[Patients] ([PatientID]);
GO

IF NOT EXISTS (SELECT 1 FROM sys.objects WHERE name = N'FK_Doctors_Specializations' AND parent_object_id = OBJECT_ID(N'[dbo].[Doctors]'))
ALTER TABLE [dbo].[Doctors] WITH CHECK
    ADD CONSTRAINT [FK_Doctors_Specializations]
    FOREIGN KEY ([SpecializationID])
    REFERENCES [dbo].[Specializations] ([SpecializationID]);
GO

IF NOT EXISTS (SELECT 1 FROM sys.objects WHERE name = N'FK_Invoices_Appointments' AND parent_object_id = OBJECT_ID(N'[dbo].[Invoices]'))
ALTER TABLE [dbo].[Invoices] WITH CHECK
    ADD CONSTRAINT [FK_Invoices_Appointments]
    FOREIGN KEY ([AppointmentID])
    REFERENCES [dbo].[Appointments] ([AppointmentID]);
GO

IF NOT EXISTS (SELECT 1 FROM sys.objects WHERE name = N'FK_MedicalRecords_Appointments' AND parent_object_id = OBJECT_ID(N'[dbo].[MedicalRecords]'))
ALTER TABLE [dbo].[MedicalRecords] WITH CHECK
    ADD CONSTRAINT [FK_MedicalRecords_Appointments]
    FOREIGN KEY ([AppointmentID])
    REFERENCES [dbo].[Appointments] ([AppointmentID]);
GO

IF NOT EXISTS (SELECT 1 FROM sys.objects WHERE name = N'FK_Prescriptions_Medications' AND parent_object_id = OBJECT_ID(N'[dbo].[Prescriptions]'))
ALTER TABLE [dbo].[Prescriptions] WITH CHECK
    ADD CONSTRAINT [FK_Prescriptions_Medications]
    FOREIGN KEY ([MedicationID])
    REFERENCES [dbo].[Medications] ([MedicationID]);
GO

IF NOT EXISTS (SELECT 1 FROM sys.objects WHERE name = N'FK_Prescriptions_Records' AND parent_object_id = OBJECT_ID(N'[dbo].[Prescriptions]'))
ALTER TABLE [dbo].[Prescriptions] WITH CHECK
    ADD CONSTRAINT [FK_Prescriptions_Records]
    FOREIGN KEY ([RecordID])
    REFERENCES [dbo].[MedicalRecords] ([RecordID]);
GO

